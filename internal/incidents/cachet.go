package incidents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var (
	incidentPath      = regexp.MustCompile(`^/incidents/([0-9a-fA-F-]{36})$`)
	incidentDateTitle = regexp.MustCompile(`^\d{1,4}[/.-]\d{1,2}[/.-]\d{1,4}$`)
)

// CachetAdapter reads bounded public Cachet HTML pages without forwarding credentials.
type CachetAdapter struct{}

func validatePublicURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return nil, errors.New("incident source must be a public HTTPS URL")
	}
	if strings.EqualFold(u.Hostname(), "localhost") {
		return nil, errors.New("localhost incident sources are not allowed")
	}
	ips, err := net.LookupIP(u.Hostname())
	if err != nil {
		return nil, fmt.Errorf("resolve incident source: %w", err)
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return nil, errors.New("private incident source addresses are not allowed")
		}
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u, nil
}

func sourceClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		_, err := validatePublicURL(req.URL.String())
		return err
	}}
}

func fetchHTML(ctx context.Context, raw string, timeout time.Duration) (*html.Node, error) {
	u, err := validatePublicURL(raw)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/html")
	resp, err := sourceClient(timeout).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("incident source returned HTTP %d", resp.StatusCode)
	}
	if value := resp.Header.Get("Content-Type"); value != "" && !strings.Contains(strings.ToLower(value), "text/html") {
		return nil, errors.New("incident source did not return HTML")
	}
	reader := io.LimitReader(resp.Body, 2<<20)
	return html.Parse(reader)
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func textContent(n *html.Node) string {
	if n == nil {
		return ""
	}
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		value := textContent(c)
		if value != "" {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(value)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
func findFirst(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n == nil {
		return nil
	}
	if match(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findFirst(c, match); found != nil {
			return found
		}
	}
	return nil
}
func descendants(n *html.Node, match func(*html.Node) bool, out *[]*html.Node) {
	if n == nil {
		return
	}
	if match(n) {
		*out = append(*out, n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		descendants(c, match, out)
	}
}
func hasClass(n *html.Node, class string) bool {
	for _, value := range strings.Fields(attr(n, "class")) {
		if value == class {
			return true
		}
	}
	return false
}
func parseTime(value string) *time.Time {
	if value == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339, value)
	}
	if err != nil {
		return nil
	}
	parsed = parsed.UTC()
	return &parsed
}
func hash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, ":")))
	return hex.EncodeToString(sum[:])
}
func isGenericIncidentTitle(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(value, ".")))
	if normalized == "" || incidentDateTitle.MatchString(normalized) {
		return true
	}
	switch normalized {
	case "operational", "all systems are operational", "reported", "investigating", "identified", "watching", "monitoring", "fixed", "resolved", "closed":
		return true
	default:
		return false
	}
}

func detailIncidentTitle(root *html.Node) string {
	var headings []*html.Node
	descendants(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && (n.Data == "h1" || n.Data == "h2")
	}, &headings)
	for _, heading := range headings {
		candidate := textContent(heading)
		if !isGenericIncidentTitle(candidate) {
			return candidate
		}
	}
	return ""
}

func incidentTitle(detailTitle, listTitle string) string {
	if listTitle != "" && (detailTitle == "" || isGenericIncidentTitle(detailTitle)) {
		return listTitle
	}
	return detailTitle
}

func normalizeStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "reported":
		return "investigating"
	case "identified":
		return "identified"
	case "watching":
		return "monitoring"
	case "fixed", "resolved", "closed":
		return "resolved"
	default:
		return "unknown"
	}
}

// discardSyntheticInitialResolved removes Cachet's header status when the parser
// also found the real non-resolved timeline event at the exact start time.
func discardSyntheticInitialResolved(updates []ExternalUpdate) []ExternalUpdate {
	if len(updates) < 2 || updates[0].Status != "resolved" {
		return updates
	}
	initialTime := updates[0].PublishedAt
	for _, update := range updates[1:] {
		if update.PublishedAt.Equal(initialTime) && update.Status != "resolved" {
			return updates[1:]
		}
	}
	return updates
}

func (CachetAdapter) ListIncidents(ctx context.Context, source Source) ([]ExternalIncident, error) {
	root, err := fetchHTML(ctx, source.BaseURL, time.Duration(source.RequestTimeoutSeconds)*time.Second)
	if err != nil {
		return nil, err
	}
	base, _ := url.Parse(source.BaseURL)
	var links []*html.Node
	descendants(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "a" && incidentPath.MatchString(func() string {
			u, e := base.Parse(attr(n, "href"))
			if e != nil {
				return ""
			}
			return u.Path
		}())
	}, &links)
	seen := map[string]bool{}
	out := make([]ExternalIncident, 0, len(links))
	for _, link := range links {
		u, _ := base.Parse(attr(link, "href"))
		match := incidentPath.FindStringSubmatch(u.Path)
		if len(match) != 2 || seen[match[1]] {
			continue
		}
		seen[match[1]] = true
		titleNode := findFirst(link, func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "h3" })
		title := textContent(titleNode)
		if title == "" {
			title = textContent(link)
		}
		incident, detailErr := (CachetAdapter{}).GetIncident(ctx, source, match[1])
		if detailErr != nil {
			incident = ExternalIncident{ExternalID: match[1], Title: title, Status: "unknown", Severity: "unknown", SourceURL: u.String()}
		}
		// The list card is scoped to the incident and is more reliable than global
		// headings such as "Operational" that may precede the detail content.
		incident.Title = incidentTitle(incident.Title, title)
		out = append(out, incident)
	}
	return out, nil
}

func (CachetAdapter) GetIncident(ctx context.Context, source Source, externalID string) (ExternalIncident, error) {
	if !incidentPath.MatchString("/incidents/" + externalID) {
		return ExternalIncident{}, errors.New("invalid incident ID")
	}
	base, err := validatePublicURL(source.BaseURL)
	if err != nil {
		return ExternalIncident{}, err
	}
	incidentURL := strings.TrimRight(base.String(), "/") + "/incidents/" + externalID
	root, err := fetchHTML(ctx, incidentURL, time.Duration(source.RequestTimeoutSeconds)*time.Second)
	if err != nil {
		return ExternalIncident{}, err
	}
	incident := ExternalIncident{ExternalID: externalID, Title: detailIncidentTitle(root), Severity: "unknown", Status: "unknown", SourceURL: incidentURL}
	var timeline []*html.Node
	descendants(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && strings.Contains(attr(n, "x-data"), "timestamp")
	}, &timeline)
	for _, item := range timeline {
		statusNode := findFirst(item, func(n *html.Node) bool { return n.Type == html.ElementNode && attr(n, "title") != "" })
		if statusNode == nil {
			statusNode = findFirst(item, func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "h3" })
		}
		timeNode := findFirst(item, func(n *html.Node) bool {
			return n.Type == html.ElementNode && n.Data == "time" && attr(n, "datetime") != ""
		})
		bodyNode := findFirst(item, func(n *html.Node) bool { return n.Type == html.ElementNode && hasClass(n, "prose-sm") })
		published := parseTime(attr(timeNode, "datetime"))
		message := textContent(bodyNode)
		statusText := attr(statusNode, "title")
		if statusText == "" {
			statusText = textContent(statusNode)
		}
		if published == nil || message == "" {
			continue
		}
		update := ExternalUpdate{Status: normalizeStatus(statusText), Message: message, PublishedAt: *published}
		update.RawHash = hash(externalID, published.Format(time.RFC3339Nano), message)
		update.ExternalID = update.RawHash
		incident.Updates = append(incident.Updates, update)
	}
	if len(incident.Updates) == 0 {
		return ExternalIncident{}, errors.New("incident detail did not contain timeline updates")
	}
	sort.Slice(incident.Updates, func(i, j int) bool { return incident.Updates[i].PublishedAt.Before(incident.Updates[j].PublishedAt) })
	incident.Updates = discardSyntheticInitialResolved(incident.Updates)
	incident.StartedAt = &incident.Updates[0].PublishedAt
	latest := incident.Updates[len(incident.Updates)-1]
	incident.Status = latest.Status
	incident.UpdatedAt = &latest.PublishedAt
	if latest.Status == "resolved" {
		incident.ResolvedAt = &latest.PublishedAt
	}
	incident.RawHash = hash(incident.ExternalID, incident.Title, incident.Status, latest.RawHash)
	return incident, nil
}
