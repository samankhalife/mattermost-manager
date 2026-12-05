package analytics

import (
	"archive/zip"
	"database/sql"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorksheetXMLPreservesCellTypes(t *testing.T) {
	location := time.FixedZone("UTC+0330", 3*3600+30*60)
	opened := time.Date(2026, 11, 12, 10, 15, 30, 0, time.UTC)
	resolved := opened.Add(2*time.Hour + 5*time.Minute)
	rows := []exportRow{{
		Period: "current", NotificationID: 70, OpenedAt: opened,
		ResolvedAt: sql.NullTime{Time: resolved, Valid: true},
		Team:       "Core & Support", Channel: "general", Customer: "customer", WorkflowStatus: "active",
		CustomerMessages: 4, AgentMessages: 1,
		FirstReplySeconds:     sql.NullInt64{Int64: 19, Valid: true},
		ResolutionSeconds:     sql.NullInt64{Int64: 7265, Valid: true},
		FirstReplySLABreached: sql.NullBool{Bool: true, Valid: true},
		ResolutionSLABreached: sql.NullBool{Bool: false, Valid: true},
		CSATScore:             sql.NullInt64{Int64: 5, Valid: true}, Location: location,
	}, {
		Period: "current", NotificationID: 71, OpenedAt: opened,
		Team: "Core", CustomerMessages: 1, AgentMessages: 0, Location: location,
	}}

	xml := worksheetXML(rows)
	for _, fragment := range []string{
		`<c r="B2"><v>70</v></c>`,
		`<c r="I2"><v>4</v></c>`,
		`<c r="J2"><v>1</v></c>`,
		`<c r="K2"><v>19</v></c>`,
		`<c r="L2"><v>7265</v></c>`,
		`<c r="M2" t="b"><v>1</v></c>`,
		`<c r="N2" t="b"><v>0</v></c>`,
		`<c r="O2"><v>5</v></c>`,
		`<c r="C2" s="1"><v>`,
		`<c r="D2" s="1"><v>`,
		`Core &amp; Support`,
	} {
		if !strings.Contains(xml, fragment) {
			t.Errorf("worksheet missing %q: %s", fragment, xml)
		}
	}
	for _, ref := range []string{"D3", "K3", "L3", "M3", "N3", "O3"} {
		if strings.Contains(xml, `r="`+ref+`"`) {
			t.Errorf("nullable cell %s should be blank: %s", ref, xml)
		}
	}
	if strings.Contains(xml, `<c r="B2" t="inlineStr"`) || strings.Contains(xml, `<c r="I2" t="inlineStr"`) {
		t.Fatal("numeric cells must not be inline strings")
	}
}

func TestWriteXLSXIncludesDateStyle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics.xlsx")
	if err := writeXLSX(path, []exportRow{{
		Period: "current", NotificationID: 1,
		OpenedAt: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC),
		Location: time.UTC,
	}}); err != nil {
		t.Fatal(err)
	}
	file, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	entries := map[string]string{}
	for _, item := range file.File {
		reader, openErr := item.Open()
		if openErr != nil {
			t.Fatal(openErr)
		}
		body, readErr := io.ReadAll(reader)
		_ = reader.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		entries[item.Name] = string(body)
	}
	if !strings.Contains(entries["xl/styles.xml"], `numFmtId="22"`) {
		t.Fatalf("date style missing: %s", entries["xl/styles.xml"])
	}
	if !strings.Contains(entries["xl/_rels/workbook.xml.rels"], `relationships/styles`) {
		t.Fatalf("style relationship missing: %s", entries["xl/_rels/workbook.xml.rels"])
	}
}
