package analytics

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var exportHeaders = []string{"period", "notification_id", "opened_at", "resolved_at", "team", "channel", "customer", "workflow_status", "customer_messages", "agent_messages", "first_reply_seconds", "resolution_seconds", "first_reply_sla_breached", "resolution_sla_breached", "csat_score"}

func (s *Service) CreateExport(ctx context.Context, actorID int64, reportType, format string, filter Filter) (ExportJob, error) {
	if actorID < 1 {
		return ExportJob{}, errors.New("export actor is required")
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format != "csv" && format != "xlsx" {
		return ExportJob{}, errors.New("analytics export format must be csv or xlsx")
	}
	reportType = strings.TrimSpace(reportType)
	switch reportType {
	case "overview", "performance", "user-insights":
	default:
		return ExportJob{}, errors.New("invalid analytics export report type")
	}
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return ExportJob{}, err
	}
	// Persist the resolved half-open range so delayed downloads match the selected UI period.
	body, err := json.Marshal(resolved.Filter)
	if err != nil {
		return ExportJob{}, err
	}
	var job ExportJob
	err = s.DB.QueryRowContext(ctx, `INSERT INTO analytics_export_jobs(requested_by,report_type,format,filters,status,started_at,expires_at) VALUES($1,$2,$3,$4,'running',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP+INTERVAL '24 hours') RETURNING id,requested_by,report_type,format,status,expires_at,created_at`, actorID, reportType, format, body).Scan(&job.ID, &job.RequestedBy, &job.ReportType, &job.Format, &job.Status, &job.ExpiresAt, &job.CreatedAt)
	if err != nil {
		return job, err
	}
	rows, err := s.exportRows(ctx, resolved)
	if err != nil {
		_ = s.failExport(ctx, job.ID, err)
		job.Status, job.LastError = "failed", err.Error()
		return job, nil
	}
	path := filepath.Join(os.TempDir(), fmt.Sprintf("mattermost-manager-analytics-%d.%s", job.ID, format))
	if format == "csv" {
		err = writeCSV(path, rows)
	} else {
		err = writeXLSX(path, rows)
	}
	if err != nil {
		_ = s.failExport(ctx, job.ID, err)
		job.Status, job.LastError = "failed", err.Error()
		return job, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		_ = s.failExport(ctx, job.ID, err)
		job.Status, job.LastError = "failed", err.Error()
		return job, nil
	}
	rowCount := int64(len(rows))
	fileSize := info.Size()
	if _, err = s.DB.ExecContext(ctx, `UPDATE analytics_export_jobs SET status='succeeded',row_count=$2,file_path=$3,file_size_bytes=$4,completed_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, job.ID, rowCount, path, fileSize); err != nil {
		_ = os.Remove(path)
		return job, err
	}
	job.Status, job.RowCount, job.FilePath, job.FileSizeBytes = "completed", &rowCount, path, &fileSize
	job.DownloadURL = fmt.Sprintf("/api/v1/analytics/exports/%d/download", job.ID)
	return job, nil
}

func (s *Service) failExport(ctx context.Context, id int64, cause error) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE analytics_export_jobs SET status='failed',last_error=$2,completed_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, cause.Error())
	return err
}

type exportRow struct {
	Period                string
	NotificationID        int64
	OpenedAt              time.Time
	ResolvedAt            sql.NullTime
	Team                  string
	Channel               string
	Customer              string
	WorkflowStatus        string
	CustomerMessages      int64
	AgentMessages         int64
	FirstReplySeconds     sql.NullInt64
	ResolutionSeconds     sql.NullInt64
	FirstReplySLABreached sql.NullBool
	ResolutionSLABreached sql.NullBool
	CSATScore             sql.NullInt64
	Location              *time.Location
}

func (s *Service) exportRows(ctx context.Context, filter ResolvedFilter) ([]exportRow, error) {
	from := filter.From
	if filter.Compare {
		from = filter.PreviousFrom
	}
	where := ` WHERE f.opened_at >= $1 AND f.opened_at < $2`
	args := []any{from, filter.To}
	if filter.Scope != ScopeTotal {
		column := map[Scope]string{
			ScopeAgent: `COALESCE(f.first_reply_agent_id,f.resolver_agent_id,f.current_owner_agent_id)::text`,
			ScopeTeam:  "f.team_id", ScopeChannel: "f.channel_id", ScopeUser: "f.customer_user_id",
		}[filter.Scope]
		where += fmt.Sprintf(" AND %s=$%d", column, len(args)+1)
		args = append(args, filter.ScopeID)
	}
	if filter.Lifecycle != LifecycleAll {
		where += fmt.Sprintf(" AND f.is_archived=$%d", len(args)+1)
		args = append(args, filter.Lifecycle == LifecycleArchived)
	}
	query := `SELECT f.notification_id,f.opened_at,f.resolved_at,f.team_name,f.channel_name,COALESCE(NULLIF(f.customer_username,''),f.customer_user_id,''),f.workflow_status,f.customer_message_count,f.agent_message_count,f.first_reply_seconds,f.resolution_seconds,f.first_reply_sla_breached,f.resolution_sla_breached,f.csat_score FROM analytics_conversation_facts f` + where + ` ORDER BY f.opened_at,f.notification_id`
	dbRows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer dbRows.Close()
	out := make([]exportRow, 0)
	for dbRows.Next() {
		var id, customerMessages, agentMessages int64
		var opened time.Time
		var resolved sql.NullTime
		var team, channel, customer, status sql.NullString
		var firstReply, resolution, csat sql.NullInt64
		var firstBreach, resolutionBreach sql.NullBool
		if err := dbRows.Scan(&id, &opened, &resolved, &team, &channel, &customer, &status, &customerMessages, &agentMessages, &firstReply, &resolution, &firstBreach, &resolutionBreach, &csat); err != nil {
			return nil, err
		}
		period := "current"
		if filter.Compare && opened.Before(filter.From) {
			period = "previous"
		}
		out = append(out, exportRow{
			Period: period, NotificationID: id, OpenedAt: opened, ResolvedAt: resolved,
			Team: team.String, Channel: channel.String, Customer: customer.String, WorkflowStatus: status.String,
			CustomerMessages: customerMessages, AgentMessages: agentMessages,
			FirstReplySeconds: firstReply, ResolutionSeconds: resolution,
			FirstReplySLABreached: firstBreach, ResolutionSLABreached: resolutionBreach,
			CSATScore: csat, Location: filter.Location,
		})
	}
	return out, dbRows.Err()
}

func nullTime(value sql.NullTime, location *time.Location) string {
	if value.Valid {
		return value.Time.In(location).Format(time.RFC3339)
	}
	return ""
}

func nullInt(value sql.NullInt64) string {
	if value.Valid {
		return strconv.FormatInt(value.Int64, 10)
	}
	return ""
}

func nullBool(value sql.NullBool) string {
	if value.Valid {
		return strconv.FormatBool(value.Bool)
	}
	return ""
}

func exportRowValues(row exportRow) []string {
	return []string{
		row.Period,
		strconv.FormatInt(row.NotificationID, 10),
		row.OpenedAt.In(row.Location).Format(time.RFC3339),
		nullTime(row.ResolvedAt, row.Location),
		row.Team, row.Channel, row.Customer, row.WorkflowStatus,
		strconv.FormatInt(row.CustomerMessages, 10), strconv.FormatInt(row.AgentMessages, 10),
		nullInt(row.FirstReplySeconds), nullInt(row.ResolutionSeconds),
		nullBool(row.FirstReplySLABreached), nullBool(row.ResolutionSLABreached), nullInt(row.CSATScore),
	}
}

func writeCSV(path string, rows []exportRow) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	writer := csv.NewWriter(file)
	err = writer.Write(exportHeaders)
	for _, row := range rows {
		if err == nil {
			err = writer.Write(exportRowValues(row))
		}
	}
	writer.Flush()
	if err == nil {
		err = writer.Error()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}

func writeXLSX(path string, rows []exportRow) (err error) {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(file)
	defer func() {
		if closeErr := archive.Close(); err == nil {
			err = closeErr
		}
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	files := map[string]string{
		"[Content_Types].xml":        `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`,
		"_rels/.rels":                `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Analytics" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`,
		"xl/styles.xml":              `<?xml version="1.0" encoding="UTF-8"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf numFmtId="0"/></cellStyleXfs><cellXfs count="2"><xf numFmtId="0" xfId="0"/><xf numFmtId="22" xfId="0" applyNumberFormat="1"/></cellXfs></styleSheet>`,
		"xl/worksheets/sheet1.xml":   worksheetXML(rows),
	}
	for name, body := range files {
		entry, createErr := archive.Create(name)
		if createErr != nil {
			return createErr
		}
		if _, writeErr := entry.Write([]byte(body)); writeErr != nil {
			return writeErr
		}
	}
	return nil
}

func worksheetXML(rows []exportRow) string {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	body.WriteString(`<row r="1">`)
	for columnIndex, value := range exportHeaders {
		writeTextCell(&body, excelColumn(columnIndex+1)+"1", value)
	}
	body.WriteString(`</row>`)
	for rowIndex, row := range rows {
		xlsxRow := rowIndex + 2
		body.WriteString(`<row r="` + strconv.Itoa(xlsxRow) + `">`)
		writeTextCell(&body, "A"+strconv.Itoa(xlsxRow), row.Period)
		writeNumberCell(&body, "B"+strconv.Itoa(xlsxRow), strconv.FormatInt(row.NotificationID, 10))
		writeDateCell(&body, "C"+strconv.Itoa(xlsxRow), row.OpenedAt, row.Location)
		if row.ResolvedAt.Valid {
			writeDateCell(&body, "D"+strconv.Itoa(xlsxRow), row.ResolvedAt.Time, row.Location)
		}
		writeTextCell(&body, "E"+strconv.Itoa(xlsxRow), row.Team)
		writeTextCell(&body, "F"+strconv.Itoa(xlsxRow), row.Channel)
		writeTextCell(&body, "G"+strconv.Itoa(xlsxRow), row.Customer)
		writeTextCell(&body, "H"+strconv.Itoa(xlsxRow), row.WorkflowStatus)
		writeNumberCell(&body, "I"+strconv.Itoa(xlsxRow), strconv.FormatInt(row.CustomerMessages, 10))
		writeNumberCell(&body, "J"+strconv.Itoa(xlsxRow), strconv.FormatInt(row.AgentMessages, 10))
		writeNullIntCell(&body, "K"+strconv.Itoa(xlsxRow), row.FirstReplySeconds)
		writeNullIntCell(&body, "L"+strconv.Itoa(xlsxRow), row.ResolutionSeconds)
		writeNullBoolCell(&body, "M"+strconv.Itoa(xlsxRow), row.FirstReplySLABreached)
		writeNullBoolCell(&body, "N"+strconv.Itoa(xlsxRow), row.ResolutionSLABreached)
		writeNullIntCell(&body, "O"+strconv.Itoa(xlsxRow), row.CSATScore)
		body.WriteString(`</row>`)
	}
	body.WriteString(`</sheetData></worksheet>`)
	return body.String()
}

func writeTextCell(body *strings.Builder, ref, value string) {
	body.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t xml:space="preserve">` + html.EscapeString(value) + `</t></is></c>`)
}

func writeNumberCell(body *strings.Builder, ref, value string) {
	body.WriteString(`<c r="` + ref + `"><v>` + value + `</v></c>`)
}

func writeDateCell(body *strings.Builder, ref string, value time.Time, location *time.Location) {
	local := value.In(location)
	wallClock := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
	serial := float64(wallClock.Unix())/86400 + 25569
	body.WriteString(`<c r="` + ref + `" s="1"><v>` + strconv.FormatFloat(serial, 'f', 10, 64) + `</v></c>`)
}

func writeNullIntCell(body *strings.Builder, ref string, value sql.NullInt64) {
	if value.Valid {
		writeNumberCell(body, ref, strconv.FormatInt(value.Int64, 10))
	}
}

func writeNullBoolCell(body *strings.Builder, ref string, value sql.NullBool) {
	if !value.Valid {
		return
	}
	encoded := "0"
	if value.Bool {
		encoded = "1"
	}
	body.WriteString(`<c r="` + ref + `" t="b"><v>` + encoded + `</v></c>`)
}

func excelColumn(column int) string {
	var value string
	for column > 0 {
		column--
		value = string(rune('A'+column%26)) + value
		column /= 26
	}
	return value
}

func (s *Service) Export(ctx context.Context, actorID, id int64) (ExportJob, error) {
	var job ExportJob
	var rowCount, fileSize sql.NullInt64
	var filePath, lastError sql.NullString
	var completed sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT id,requested_by,report_type,format,status,row_count,file_path,file_size_bytes,last_error,expires_at,created_at,completed_at FROM analytics_export_jobs WHERE id=$1 AND requested_by=$2`, id, actorID).Scan(&job.ID, &job.RequestedBy, &job.ReportType, &job.Format, &job.Status, &rowCount, &filePath, &fileSize, &lastError, &job.ExpiresAt, &job.CreatedAt, &completed)
	if rowCount.Valid {
		job.RowCount = &rowCount.Int64
	}
	if filePath.Valid {
		job.FilePath = filePath.String
	}
	if fileSize.Valid {
		job.FileSizeBytes = &fileSize.Int64
	}
	if lastError.Valid {
		job.LastError = lastError.String
	}
	if completed.Valid {
		job.CompletedAt = &completed.Time
	}
	if job.Status == "pending" {
		job.Status = "queued"
	}
	if job.Status == "succeeded" {
		job.Status = "completed"
		job.DownloadURL = fmt.Sprintf("/api/v1/analytics/exports/%d/download", job.ID)
	}
	return job, err
}
