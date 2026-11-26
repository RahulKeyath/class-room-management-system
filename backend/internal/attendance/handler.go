package attendance

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// nowFunc is the clock dates and sessions are placed against; tests replace it.
var nowFunc = time.Now

const (
	maxBodyBytes  = 256 << 10
	maxBatchSize  = 500
	maxRemarksLen = 255
)

// RequireRole restricts a route to the given role slugs.
var RequireRole = httpx.RequireRole

// Handler exposes HTTP endpoints for the attendance domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new attendance HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// GetRoster handles GET /api/v1/attendance/roster?section_id=&date=&period_id=
func (h *Handler) GetRoster(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := httpx.QueryID(w, r, "section_id")
	if !ok {
		return
	}
	if sectionID == nil {
		httpx.WriteError(w, http.StatusBadRequest, "section_id is required")
		return
	}
	date, ok := httpx.QueryDate(w, r, nowFunc())
	if !ok {
		return
	}
	periodID, ok := httpx.QueryID32(w, r, "period_id")
	if !ok {
		return
	}
	roster, err := h.service.GetRoster(r.Context(), actor, *sectionID, date, periodID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load roster")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, roster)
}

// SaveBatch handles POST /api/v1/attendance/batch
func (h *Handler) SaveBatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req BatchAttendanceRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	date, msg := normalizeBatch(&req, nowFunc())
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.SaveBatch(r.Context(), actor, req, date)
	if err != nil {
		writeServiceError(w, r, err, "failed to save attendance")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetActiveSession handles GET /api/v1/attendance/active-session
func (h *Handler) GetActiveSession(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	session, err := h.service.GetActiveSession(r.Context(), actor.InstitutionID, actor.UserID, nowFunc())
	if err != nil {
		writeServiceError(w, r, err, "failed to find the current class")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, session)
}

// ListSectionsSummary handles GET /api/v1/attendance/sections?date=&period_id=&term_id=
func (h *Handler) ListSectionsSummary(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	date, ok := httpx.QueryDate(w, r, nowFunc())
	if !ok {
		return
	}
	periodID, ok := httpx.QueryID32(w, r, "period_id")
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	summary, err := h.service.ListSectionsSummary(r.Context(), actor, date, periodID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load section attendance")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, summary)
}

// GetStats handles GET /api/v1/attendance/stats?date=&period_id=
func (h *Handler) GetStats(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	date, ok := httpx.QueryDate(w, r, nowFunc())
	if !ok {
		return
	}
	periodID, ok := httpx.QueryID32(w, r, "period_id")
	if !ok {
		return
	}
	stats, err := h.service.GetStats(r.Context(), actor.InstitutionID, date, periodID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load attendance totals")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, stats)
}

// ListAtRisk handles GET /api/v1/attendance/at-risk?term_id=
func (h *Handler) ListAtRisk(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	resp, err := h.service.ListAtRisk(r.Context(), actor.InstitutionID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list at-risk students")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// MyHistory handles GET /api/v1/attendance/my?student_id=&term_id=
func (h *Handler) MyHistory(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	studentID, ok := httpx.QueryID(w, r, "student_id")
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	history, err := h.service.MyHistory(r.Context(), actor, studentID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load attendance history")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, history)
}

// normalizeBatch trims remarks, parses the date and returns the first problem
// found. Attendance cannot be recorded ahead of the day it is now.
func normalizeBatch(req *BatchAttendanceRequest, now time.Time) (time.Time, string) {
	switch {
	case req.SectionID <= 0:
		return time.Time{}, "section_id is required"
	case req.PeriodID != nil && *req.PeriodID <= 0:
		return time.Time{}, "period_id is invalid"
	case len(req.Records) == 0:
		return time.Time{}, "records must not be empty"
	case len(req.Records) > maxBatchSize:
		return time.Time{}, fmt.Sprintf("at most %d records can be saved at once", maxBatchSize)
	}
	date, err := time.Parse(dateLayout, strings.TrimSpace(req.Date))
	if err != nil {
		return time.Time{}, "date must be YYYY-MM-DD"
	}
	if date.Format(dateLayout) > now.Format(dateLayout) {
		return time.Time{}, "attendance cannot be recorded for a future date"
	}

	seen := make(map[int64]bool, len(req.Records))
	for i := range req.Records {
		rec := &req.Records[i]
		rec.Remarks = strings.TrimSpace(rec.Remarks)
		switch {
		case rec.StudentID <= 0:
			return time.Time{}, "every record needs a student_id"
		case seen[rec.StudentID]:
			return time.Time{}, fmt.Sprintf("student %d appears more than once", rec.StudentID)
		case !rec.Status.Valid():
			return time.Time{}, "status must be present, absent, late or excused"
		case utf8.RuneCountInString(rec.Remarks) > maxRemarksLen:
			return time.Time{}, fmt.Sprintf("remarks must be at most %d characters", maxRemarksLen)
		}
		seen[rec.StudentID] = true
	}
	return date, ""
}

func actorFrom(w http.ResponseWriter, r *http.Request) (Actor, bool) {
	actor, ok := httpx.ActorFrom(w, r)
	return Actor(actor), ok
}

// writeServiceError maps domain errors to responses; anything else stays internal.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	switch {
	case errors.Is(err, ErrSectionNotFound), errors.Is(err, ErrPeriodNotFound), errors.Is(err, ErrStudentNotFound),
		errors.Is(err, ErrTermNotFound), errors.Is(err, ErrNoHistory):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrNotAssigned):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrBreakPeriod), errors.Is(err, ErrStudentNotInSection), errors.Is(err, ErrDateOutsideTerm),
		errors.Is(err, ErrInvalidReference):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSectionClosed):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.ServerError(w, r, err, fallback)
	}
}
