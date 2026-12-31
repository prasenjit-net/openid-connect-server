package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func auditFilter(q url.Values) (identity.AuditFilter, error) {
	filter := identity.AuditFilter{Query: q.Get("q"), Action: identity.AuditAction(q.Get("action")), Result: q.Get("result")}
	if len(filter.Query) > 254 {
		return filter, identity.ValidationError("Search is too long.")
	}
	for name, target := range map[string]*time.Time{"from": &filter.From, "to": &filter.To} {
		if raw := q.Get(name); raw != "" {
			value, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return filter, identity.ValidationError("Enter " + name + " as an RFC 3339 date and time.")
			}
			*target = value
		}
	}
	return filter, nil
}

func (h *authHandler) auditLog(w http.ResponseWriter, r *http.Request) {
	filter, err := auditFilter(r.URL.Query())
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" && err == nil {
		if page, err = strconv.Atoi(raw); err != nil || page < 1 {
			err = identity.ValidationError("Page must be a positive integer.")
		}
	}
	if err != nil {
		h.failure(w, err)
		return
	}
	result, err := h.service.AuditLog(r.Context(), current(r).Session.Hash, filter, page)
	if err != nil {
		h.failure(w, err)
		return
	}
	respondJSON(w, 200, struct {
		identity.AuditList
		RetentionHours int `json:"retentionHours"`
	}{result, int(h.cfg.Audit.Retention.Hours())})
}

// auditExport builds the whole file before answering, so that a failure is
// reported instead of leaving a file that looks complete.
func (h *authHandler) auditExport(w http.ResponseWriter, r *http.Request) {
	filter, err := auditFilter(r.URL.Query())
	format := r.URL.Query().Get("format")
	if err == nil && format != "csv" && format != "json" {
		err = identity.ValidationError("Format must be csv or json.")
	}
	if err != nil {
		h.failure(w, err)
		return
	}
	entries, err := h.service.ExportAuditLog(r.Context(), current(r).Session.Hash, filter)
	if err != nil {
		h.failure(w, err)
		return
	}
	var body bytes.Buffer
	contentType := "application/json"
	if format == "csv" {
		contentType = "text/csv; charset=utf-8"
		err = writeAuditCSV(&body, entries)
	} else {
		err = json.NewEncoder(&body).Encode(entries)
	}
	if err != nil {
		h.failure(w, err)
		return
	}
	// A large file can take longer to send than the server normally allows.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="audit-log-`+time.Now().UTC().Format("20060102-150405")+"."+format+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body.Bytes())
}

func writeAuditCSV(body *bytes.Buffer, entries []identity.AuditEntry) error {
	out := csv.NewWriter(body)
	_ = out.Write([]string{"id", "time", "action", "result", "actor_kind", "actor_id", "actor_name", "target_kind", "target_id", "target_name", "detail", "address", "request_id", "session_id"})
	for _, e := range entries {
		row := []string{e.ID, e.At.Format(time.RFC3339Nano), string(e.Action), e.Result, e.Actor.Kind, e.Actor.ID, e.Actor.Name, e.Target.Kind, e.Target.ID, e.Target.Name, e.Detail, e.Address, e.RequestID, e.SessionID}
		for i, value := range row {
			// Names and request IDs come from outside. Stop spreadsheets from
			// running them as formulas.
			if value != "" && strings.ContainsRune("=+-@", rune(value[0])) {
				row[i] = "'" + value
			}
		}
		_ = out.Write(row)
	}
	out.Flush()
	return out.Error()
}
