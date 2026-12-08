package audit

import (
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

const (
	defaultPageSize = 50
	maxPageSize     = 100
	// defaultWindow is the span read when none is asked for: recent enough
	// for the scan to stay within a couple of partitions
	defaultWindow = 30 * 24 * time.Hour
	// maxWindow bounds any one read or export
	maxWindow = 366 * 24 * time.Hour
	// MaxExportRows bounds an export; a larger one is cut, and says so
	MaxExportRows    = 10_000
	defaultStatsDays = 7
	maxStatsDays     = 90
	maxSearchLength  = 200
)

var actionPattern = regexp.MustCompile(`^[a-z0-9_.-]{1,80}$`)

// Handler serves an institution's audit trail to accounts granted
// system.audit (checked by the router).
type Handler struct {
	service *Service
	now     func() time.Time
}

// NewHandler creates a new audit HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service, now: time.Now}
}

// List handles GET /api/v1/audit-logs: a page of events, newest first.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	filter, err := ParseFilter(query, h.now())
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit := defaultPageSize
	if raw := query.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxPageSize {
			httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("limit must be between 1 and %d", maxPageSize))
			return
		}
		limit = n
	}
	after, err := parseCursor(query)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	page, err := h.service.List(r.Context(), institutionID, filter, after, limit)
	if err != nil {
		httpx.ServerError(w, r, err, "failed to list audit events")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// Stats handles GET /api/v1/audit-logs/stats.
func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	days := defaultStatsDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxStatsDays {
			httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("days must be between 1 and %d", maxStatsDays))
			return
		}
		days = n
	}
	stats, err := h.service.Stats(r.Context(), institutionID, days, h.now())
	if err != nil {
		httpx.ServerError(w, r, err, "failed to load audit stats")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, stats)
}

// csvHeader is the export's first row.
var csvHeader = []string{
	"id", "created_at", "category", "action", "outcome", "severity",
	"actor_user_id", "actor_name", "actor_email", "actor_role", "actor_identifier",
	"resource_type", "resource_id", "resource_label", "summary",
	"request_id", "ip_address", "user_agent", "changes", "metadata",
}

// ExportCSV handles GET /api/v1/audit-logs/export: up to MaxExportRows events
// matching the same filters as List, as CSV. A larger export is cut, with
// X-Export-Truncated: true. Every export is itself recorded (audit.exported).
func (h *Handler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	now := h.now()
	filter, err := ParseFilter(r.URL.Query(), now)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	items, truncated, err := h.service.Export(r.Context(), institutionID, filter, MaxExportRows)
	if err != nil {
		httpx.ServerError(w, r, err, "failed to export audit events")
		return
	}

	header := w.Header()
	header.Set("Content-Type", "text/csv; charset=utf-8")
	header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="audit-log-%s.csv"`, now.UTC().Format("20060102-150405")))
	header.Set("Cache-Control", "no-store")
	header.Set("X-Export-Count", strconv.Itoa(len(items)))
	header.Set("X-Export-Truncated", strconv.FormatBool(truncated))
	w.WriteHeader(http.StatusOK)

	out := csv.NewWriter(w)
	_ = out.Write(csvHeader)
	for _, it := range items {
		var actorID string
		if it.ActorUserID != nil {
			actorID = strconv.FormatInt(*it.ActorUserID, 10)
		}
		_ = out.Write(neutralizeRow([]string{
			strconv.FormatInt(it.ID, 10), it.CreatedAt, it.Category, it.Action, it.Outcome, it.Severity,
			actorID, it.ActorName, it.ActorEmail, it.ActorRoleSlug, it.ActorIdentifier,
			it.ResourceType, it.ResourceID, it.ResourceLabel, it.Summary,
			it.RequestID, it.IPAddress, it.UserAgent, string(it.Changes), string(it.Metadata),
		}))
	}
	out.Flush()
}

// neutralizeRow defuses spreadsheet formulas: every cell a spreadsheet would
// evaluate (NeutralizeCell) is prefixed with ', so it is shown as text.
func neutralizeRow(cells []string) []string {
	for i, c := range cells {
		cells[i] = NeutralizeCell(c)
	}
	return cells
}

// NeutralizeCell prefixes a cell a spreadsheet would read as a formula with
// ': one starting with a tab or carriage return, or with =, +, - or @ once
// any leading spaces, tabs and carriage returns (which spreadsheets skip) are
// passed over.
func NeutralizeCell(c string) string {
	if c == "" {
		return c
	}
	trimmed := strings.TrimLeft(c, " \t\r")
	if strings.ContainsRune("\t\r", rune(c[0])) || (trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0]))) {
		return "'" + c
	}
	return c
}

// ParseFilter reads the filters List and ExportCSV share, refusing any that
// is malformed. The window defaults to the defaultWindow up to now.
func ParseFilter(query url.Values, now time.Time) (Filter, error) {
	var f Filter
	var err error
	if f.To, err = parseTime(query.Get("to"), true); err != nil {
		return f, fmt.Errorf("to: %w", err)
	}
	if f.From, err = parseTime(query.Get("from"), false); err != nil {
		return f, fmt.Errorf("from: %w", err)
	}
	if f.To.IsZero() {
		f.To = now
	}
	if f.From.IsZero() {
		f.From = f.To.Add(-defaultWindow)
	}
	if f.From.After(f.To) {
		return f, errors.New("from must not be after to")
	}
	if f.To.Sub(f.From) > maxWindow {
		return f, fmt.Errorf("the window may span at most %d days", int(maxWindow/(24*time.Hour)))
	}

	enum := func(param string, allowed []string) (string, error) {
		v := query.Get(param)
		if v != "" && !oneOf(v, allowed) {
			return "", fmt.Errorf("%s must be one of %s", param, strings.Join(allowed, ", "))
		}
		return v, nil
	}
	if f.Category, err = enum("category", Categories); err != nil {
		return f, err
	}
	if f.Outcome, err = enum("outcome", Outcomes); err != nil {
		return f, err
	}
	if f.Severity, err = enum("severity", Severities); err != nil {
		return f, err
	}
	if f.Action = query.Get("action"); f.Action != "" && !actionPattern.MatchString(f.Action) {
		return f, errors.New("action must be an action name such as role.updated")
	}
	if raw := query.Get("actor_user_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return f, errors.New("invalid actor_user_id parameter")
		}
		f.ActorUserID = id
	}
	bounded := func(param string, n int) (string, error) {
		v := strings.TrimSpace(query.Get(param))
		if len(v) > n {
			return "", fmt.Errorf("%s must be at most %d characters", param, n)
		}
		return v, nil
	}
	if f.ResourceType, err = bounded("resource_type", maxResourceType); err != nil {
		return f, err
	}
	if f.ResourceID, err = bounded("resource_id", maxResourceID); err != nil {
		return f, err
	}
	if f.RequestID, err = bounded("request_id", maxRequestID); err != nil {
		return f, err
	}
	if f.Search, err = bounded("q", maxSearchLength); err != nil {
		return f, err
	}
	return f, nil
}

// parseTime reads an RFC 3339 time or a calendar day (UTC). A day read as
// an end bound means the end of that day.
func parseTime(raw string, end bool) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, nil
	}
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return time.Time{}, errors.New("must be an RFC 3339 time or a YYYY-MM-DD date")
	}
	if end {
		return day.Add(24*time.Hour - time.Microsecond), nil
	}
	return day, nil
}

type cursorToken struct {
	CreatedAt string `json:"t"`
	ID        int64  `json:"id"`
}

// EncodeCursor makes c an opaque page token.
func EncodeCursor(c Cursor) string {
	raw, _ := json.Marshal(cursorToken{CreatedAt: c.CreatedAt.UTC().Format(time.RFC3339Nano), ID: c.ID})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeCursor reads a token EncodeCursor made.
func DecodeCursor(token string) (Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) > 256 {
		return Cursor{}, errors.New("invalid cursor")
	}
	var t cursorToken
	if err := json.Unmarshal(raw, &t); err != nil || t.ID <= 0 {
		return Cursor{}, errors.New("invalid cursor")
	}
	at, err := time.Parse(time.RFC3339Nano, t.CreatedAt)
	if err != nil {
		return Cursor{}, errors.New("invalid cursor")
	}
	return Cursor{CreatedAt: at, ID: t.ID}, nil
}

// parseCursor reads the page to start below: an opaque cursor, or an
// explicit before_created_at and before_id.
func parseCursor(query url.Values) (*Cursor, error) {
	if token := query.Get("cursor"); token != "" {
		c, err := DecodeCursor(token)
		if err != nil {
			return nil, err
		}
		return &c, nil
	}
	rawAt, rawID := query.Get("before_created_at"), query.Get("before_id")
	if rawAt == "" && rawID == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339Nano, rawAt)
	if err != nil {
		return nil, errors.New("before_created_at must be an RFC 3339 time")
	}
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return nil, errors.New("before_id must be a positive id")
	}
	return &Cursor{CreatedAt: at, ID: id}, nil
}
