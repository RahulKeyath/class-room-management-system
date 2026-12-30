package staffattendance

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// maxBodyBytes bounds a JSON body: a register save of MaxBatchEntries
// entries, each with its remark, fits well within it.
const maxBodyBytes = 256 << 10

// Handler serves /api/v1/staff-attendance. The router admits accounts by
// permission; the service holds each to what its permissions reach. The
// institution is always the token's: a request naming one is refused.
type Handler struct {
	service *Service
}

// NewHandler creates the staff attendance HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// RejectInstitutionParam refuses a request whose query names an
// institution: the institution is the signed-in account's, never the
// request's.
func RejectInstitutionParam(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("institution_id") || q.Has("institutionId") {
			httpx.WriteError(w, http.StatusBadRequest, "institution_id is not accepted: the institution is your account's")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// writeServiceError answers a service error with its status: 404, 403,
// 400, 409, or 500 (logged, details withheld).
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
	case errors.Is(err, ErrNoStaffProfile):
		httpx.WriteError(w, http.StatusNotFound, ErrNoStaffProfile.Error())
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrValidation), errors.Is(err, ErrInvalidTarget):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrInvalidState), errors.Is(err, ErrConflict):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.ServerError(w, r, err, msg)
	}
}

// decode reads a JSON body of one object into dest, strictly: a field dest
// does not have (institution_id among them) is refused, as is anything
// after the object. An empty body leaves dest as it is when optional.
func decode(w http.ResponseWriter, r *http.Request, dest any, optional bool) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	err := dec.Decode(dest)
	if errors.Is(err, io.EOF) && optional {
		return true
	}
	if err == nil {
		if dec.More() {
			httpx.WriteError(w, http.StatusBadRequest, "request body must be one JSON object")
			return false
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			httpx.WriteError(w, http.StatusBadRequest, "request body must be one JSON object")
			return false
		}
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body must be at most %d bytes", maxBodyBytes))
		return false
	}
	msg := "invalid request body"
	if strings.HasPrefix(err.Error(), "json: unknown field ") {
		msg = "invalid request body: " + strings.TrimPrefix(err.Error(), "json: ")
	}
	httpx.WriteError(w, http.StatusBadRequest, msg)
	return false
}

func queryLimit(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return DefaultPageSize, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > MaxPageSize {
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("limit must be between 1 and %d", MaxPageSize))
		return 0, false
	}
	return n, true
}

// queryOffset reads an optional utc_offset_minutes parameter (the service
// checks its range).
func queryOffset(w http.ResponseWriter, r *http.Request) (*int, bool) {
	raw := r.URL.Query().Get("utc_offset_minutes")
	if raw == "" {
		return nil, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "utc_offset_minutes must be a whole number of minutes")
		return nil, false
	}
	return &n, true
}

func queryBool(w http.ResponseWriter, r *http.Request, name string) (bool, bool) {
	switch strings.ToLower(r.URL.Query().Get(name)) {
	case "", "false", "0":
		return false, true
	case "true", "1":
		return true, true
	}
	httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("%s must be true or false", name))
	return false, false
}

func pathID(w http.ResponseWriter, r *http.Request, what string) (int64, bool) {
	return httpx.PathID(w, r, "id", 64, "invalid "+what+" id")
}

// ── Everyone with the module ───────────────────────────────────────

// Summary handles GET /staff-attendance/summary: what the account may do,
// its own day, and today's register, queue and cover. Query:
// utc_offset_minutes.
func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	out, err := h.service.Summary(r.Context(), actor, off)
	if err != nil {
		writeServiceError(w, r, err, "failed to summarise staff attendance")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GetPolicy handles GET /staff-attendance/policy.
func (h *Handler) GetPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	out, err := h.service.GetPolicy(r.Context(), actor)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the attendance policy")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// LeaveTypes handles GET /staff-attendance/leave-types. Query:
// include_archived (managers only).
func (h *Handler) LeaveTypes(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	archived, ok := queryBool(w, r, "include_archived")
	if !ok {
		return
	}
	out, err := h.service.ListLeaveTypes(r.Context(), actor, archived)
	if err != nil {
		writeServiceError(w, r, err, "failed to list leave types")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GetLeave handles GET /staff-attendance/leaves/{id}: one's own leave, or
// anyone's with view, mark or manage.
func (h *Handler) GetLeave(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "leave")
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	out, err := h.service.GetLeave(r.Context(), actor, id, off)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the leave request")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── The account's own ──────────────────────────────────────────────

// Self handles GET /staff-attendance/self. Query: month (YYYY-MM),
// utc_offset_minutes.
func (h *Handler) Self(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	out, err := h.service.Self(r.Context(), actor, r.URL.Query().Get("month"), off)
	if err != nil {
		writeServiceError(w, r, err, "failed to load your attendance")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// CheckIn handles POST /staff-attendance/self/check-in.
func (h *Handler) CheckIn(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in CheckInput
	if !decode(w, r, &in, true) {
		return
	}
	out, err := h.service.CheckIn(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to check in")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// CheckOut handles POST /staff-attendance/self/check-out.
func (h *Handler) CheckOut(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in CheckInput
	if !decode(w, r, &in, true) {
		return
	}
	out, err := h.service.CheckOut(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to check out")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// MyLeave handles GET /staff-attendance/leaves/my. Query: status, cursor,
// limit, utc_offset_minutes.
func (h *Handler) MyLeave(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	out, err := h.service.MyLeave(r.Context(), actor, q.Get("status"), q.Get("cursor"), limit, off)
	if err != nil {
		writeServiceError(w, r, err, "failed to list your leave")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Balances handles GET /staff-attendance/leaves/balances. Query: year,
// utc_offset_minutes.
func (h *Handler) Balances(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	year := 0
	if raw := r.URL.Query().Get("year"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1970 || n > 9999 {
			httpx.WriteError(w, http.StatusBadRequest, "year must be a four-digit year")
			return
		}
		year = n
	}
	out, err := h.service.Balances(r.Context(), actor, year, off)
	if err != nil {
		writeServiceError(w, r, err, "failed to read your leave balances")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ApplyLeave handles POST /staff-attendance/leaves.
func (h *Handler) ApplyLeave(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in LeaveInput
	if !decode(w, r, &in, false) {
		return
	}
	out, err := h.service.ApplyLeave(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to apply for leave")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// CancelLeave handles POST /staff-attendance/leaves/{id}/cancel.
func (h *Handler) CancelLeave(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "leave")
	if !ok {
		return
	}
	var in CancelInput
	if !decode(w, r, &in, true) {
		return
	}
	out, err := h.service.CancelLeave(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to cancel the leave request")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// MyCoverages handles GET /staff-attendance/coverages/my. Query: cursor, limit.
func (h *Handler) MyCoverages(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	out, err := h.service.MyCoverages(r.Context(), actor, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		writeServiceError(w, r, err, "failed to list your duties")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── The institution's ──────────────────────────────────────────────

// Register handles GET /staff-attendance/register. Query: date,
// department_id, status (or unmarked), q, cursor, limit.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	dept, ok := httpx.QueryID32(w, r, "department_id")
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	out, err := h.service.Register(r.Context(), actor, RegisterFilter{
		Date: q.Get("date"), DepartmentID: dept, Status: q.Get("status"), Search: q.Get("q"), Cursor: q.Get("cursor"), Limit: limit,
		UTCOffsetMinutes: off,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to load the register")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// SaveRegister handles POST /staff-attendance/register/batch.
func (h *Handler) SaveRegister(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in RegisterBatch
	if !decode(w, r, &in, false) {
		return
	}
	out, err := h.service.SaveRegister(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to save the register")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ListLeave handles GET /staff-attendance/leaves. Query: status, staff_id,
// department_id, from, to, q, cursor, limit, utc_offset_minutes.
func (h *Handler) ListLeave(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	staff, ok := httpx.QueryID(w, r, "staff_id")
	if !ok {
		return
	}
	dept, ok := httpx.QueryID32(w, r, "department_id")
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	out, err := h.service.ListLeave(r.Context(), actor, LeaveFilter{
		Status: q.Get("status"), StaffID: staff, DepartmentID: dept, From: q.Get("from"), To: q.Get("to"),
		Search: q.Get("q"), Cursor: q.Get("cursor"), Limit: limit,
	}, off)
	if err != nil {
		writeServiceError(w, r, err, "failed to list leave requests")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Coverages handles GET /staff-attendance/coverages. Query: date.
func (h *Handler) Coverages(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	out, err := h.service.CoverageDay(r.Context(), actor, r.URL.Query().Get("date"), off)
	if err != nil {
		writeServiceError(w, r, err, "failed to list cover")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Candidates handles GET /staff-attendance/coverages/candidates. Query:
// date, slot_id.
func (h *Handler) Candidates(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	slot, ok := httpx.QueryID(w, r, "slot_id")
	if !ok {
		return
	}
	if slot == nil {
		httpx.WriteError(w, http.StatusBadRequest, "slot_id is required")
		return
	}
	out, err := h.service.Candidates(r.Context(), actor, r.URL.Query().Get("date"), *slot)
	if err != nil {
		writeServiceError(w, r, err, "failed to list substitutes")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// AssignSubstitute handles POST /staff-attendance/coverages.
func (h *Handler) AssignSubstitute(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in CoverageInput
	if !decode(w, r, &in, false) {
		return
	}
	out, err := h.service.AssignSubstitute(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to assign cover")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// SetCoverageStatus handles PATCH /staff-attendance/coverages/{id}/status.
func (h *Handler) SetCoverageStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "coverage")
	if !ok {
		return
	}
	var in CoverageStatusInput
	if !decode(w, r, &in, false) {
		return
	}
	out, err := h.service.SetCoverageStatus(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to update the cover")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Export handles GET /staff-attendance/export: a CSV report. Query: kind
// (summary, daily), from, to, department_id, staff_id.
func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	dept, ok := httpx.QueryID32(w, r, "department_id")
	if !ok {
		return
	}
	staff, ok := httpx.QueryID(w, r, "staff_id")
	if !ok {
		return
	}
	off, ok := queryOffset(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	out, err := h.service.Export(r.Context(), actor, ExportFilter{
		Kind: q.Get("kind"), From: q.Get("from"), To: q.Get("to"), DepartmentID: dept, StaffID: staff,
		UTCOffsetMinutes: off,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to export staff attendance")
		return
	}
	header := w.Header()
	header.Set("Content-Type", "text/csv; charset=utf-8")
	header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="staff-attendance-%s-%s-to-%s.csv"`, out.Kind, out.From, out.To))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", "private, no-store")
	header.Set("X-Export-Count", strconv.Itoa(len(out.Rows)))
	header.Set("X-Export-Truncated", strconv.FormatBool(out.Truncated))
	w.WriteHeader(http.StatusOK)
	cw := csv.NewWriter(w)
	_ = cw.Write(neutralize(out.Header))
	for _, row := range out.Rows {
		_ = cw.Write(neutralize(row))
	}
	cw.Flush()
}

// neutralize defuses every cell a spreadsheet would evaluate as a formula.
func neutralize(cells []string) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = audit.NeutralizeCell(c)
	}
	return out
}

// ── Managers ───────────────────────────────────────────────────────

// UpdatePolicy handles PUT /staff-attendance/policy.
func (h *Handler) UpdatePolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in PolicyInput
	if !decode(w, r, &in, false) {
		return
	}
	out, err := h.service.UpdatePolicy(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to save the attendance policy")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// CreateLeaveType handles POST /staff-attendance/leave-types.
func (h *Handler) CreateLeaveType(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in LeaveTypeInput
	if !decode(w, r, &in, false) {
		return
	}
	out, err := h.service.CreateLeaveType(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to create the leave type")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// UpdateLeaveType handles PUT /staff-attendance/leave-types/{id}.
func (h *Handler) UpdateLeaveType(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "leave type")
	if !ok {
		return
	}
	var in LeaveTypeInput
	if !decode(w, r, &in, false) {
		return
	}
	out, err := h.service.UpdateLeaveType(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to update the leave type")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ApproveLeave handles POST /staff-attendance/leaves/{id}/approve.
func (h *Handler) ApproveLeave(w http.ResponseWriter, r *http.Request) { h.decide(w, r, true) }

// RejectLeave handles POST /staff-attendance/leaves/{id}/reject.
func (h *Handler) RejectLeave(w http.ResponseWriter, r *http.Request) { h.decide(w, r, false) }

func (h *Handler) decide(w http.ResponseWriter, r *http.Request, approve bool) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "leave")
	if !ok {
		return
	}
	var in DecisionInput
	if !decode(w, r, &in, true) {
		return
	}
	out, err := h.service.DecideLeave(r.Context(), actor, id, approve, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to decide the leave request")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
