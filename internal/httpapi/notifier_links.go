package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
)

func (h handler) notifierMattermostBaseURL(ctx context.Context, request *http.Request) string {
	var publicURL, serverURL string
	if err := h.d.DB.QueryRowContext(ctx, `SELECT COALESCE(public_url,''),server_url FROM mattermost_configs WHERE is_active=TRUE ORDER BY id LIMIT 1`).Scan(&publicURL, &serverURL); err != nil {
		return ""
	}
	baseURL := strings.TrimSpace(publicURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(serverURL)
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	if isLoopbackHostname(parsed.Hostname()) && request != nil {
		requestHost := request.Host
		if forwarded := strings.TrimSpace(strings.Split(request.Header.Get("X-Forwarded-Host"), ",")[0]); forwarded != "" {
			requestHost = forwarded
		}
		if host := hostnameWithoutPort(requestHost); host != "" && !isLoopbackHostname(host) {
			port := parsed.Port()
			if port != "" {
				parsed.Host = net.JoinHostPort(host, port)
			} else {
				parsed.Host = host
			}
		}
	}
	return strings.TrimRight(parsed.String(), "/")
}

func hostnameWithoutPort(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(value, "[]")
}

func notifierThreadURL(baseURL, teamName, postID string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	postID = strings.TrimSpace(postID)
	if baseURL == "" || postID == "" {
		return ""
	}
	teamName = strings.Trim(strings.TrimSpace(teamName), "/")
	if teamName == "" {
		return baseURL + "/pl/" + url.PathEscape(postID)
	}
	return baseURL + "/" + url.PathEscape(teamName) + "/pl/" + url.PathEscape(postID)
}

func isLoopbackHostname(value string) bool {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "localhost" {
		return true
	}
	ip := net.ParseIP(value)
	return ip != nil && ip.IsLoopback()
}
