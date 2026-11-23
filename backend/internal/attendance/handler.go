package attendance

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
)

// nowFunc is the clock dates and sessions are placed against; tests replace it.
var nowFunc = time.Now

const (
	maxBodyBytes  = 256 << 10
	maxBatchSize  = 500
	maxRemarksLen = 255
)

// Handler exposes HTTP endpoints for the attendance domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new attendance HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// RequireRole restricts a route to the given role slugs.
func RequireRole(slugs ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if slug, _ := auth.RoleSlugFromContext(r.Context()); !slices.Contains(slugs, slug) {
				writeError(w, http.StatusForbidden, "you do not have access to this resource")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// GetRoster handles GET /api/v1/attendance/roster?section_id=&date=&period_id=
func (h *Handler) GetRoster(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := queryID(w, r, "section_id")
	if !ok {
		return
	}
	if sectionID == nil {
		writeError(w, http.StatusBadRequest, "section_id is required")
		return
	}
	date, ok := queryDate(w, r, nowFunc())
	if !ok {
		return
	}
	periodID, ok := queryID32(w, r, "period_id")
	if !ok {
		return
	}
	roster, err := h.service.GetRoster(r.Context(), actor, *sectionID, date, periodID)
	if err != nil {
		writeServiceError(w, err, "failed to load roster")
		return
	}
	writeJSON(w, http.StatusOK, roster)
}

// SaveBatch handles POST /api/v1/attendance/batch
func (h *Handler) SaveBatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req BatchAttendanceRequest
	if !decodeBody(w, r, &req) {
		return
	}
	date, msg := normalizeBatch(&req, nowFunc())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.SaveBatch(r.Context(), actor, req, date)
	if err != nil {
		writeServiceError(w, err, "failed to save attendance")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GetActiveSession handles GET /api/v1/attendance/active-session
func (h *Handler) GetActiveSession(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	session, err := h.service.GetActiveSession(r.Context(), actor.InstitutionID, actor.UserID, nowFunc())
	if err != nil {
		writeServiceError(w, err, "failed to find the current class")
		return
	}
	writeJSON(w, http.StatusOK, session)
}

// ListSectionsSummary handles GET /api/v1/attendance/sections?date=&period_id=&term_id=
func (h *Handler) ListSectionsSummary(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	date, ok := queryDate(w, r, nowFunc())
	if !ok {
		return
	}
	periodID, ok := queryID32(w, r, "period_id")
	if !ok {
		return
	}
	termID, ok := queryID32(w, r, "term_id")
	if !ok {
		return
	}
	summary, err := h.service.ListSectionsSummary(r.Context(), actor, date, periodID, termID)
	if err != nil {
		writeServiceError(w, err, "failed to load section attendance")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// GetStats handles GET /api/v1/attendance/stats?date=&period_id=
func (h *Handler) GetStats(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	date, ok := queryDate(w, r, nowFunc())
	if !ok {
		return
	}
	periodID, ok := queryID32(w, r, "period_id")
	if !ok {
		return
	}
	stats, err := h.service.GetStats(r.Context(), actor.InstitutionID, date, periodID)
	if err != nil {
		writeServiceError(w, err, "failed to load attendance totals")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// ListAtRisk handles GET /api/v1/attendance/at-risk?term_id=
func (h *Handler) ListAtRisk(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	termID, ok := queryID32(w, r, "term_id")
	if !ok {
		return
	}
	resp, err := h.service.ListAtRisk(r.Context(), actor.InstitutionID, termID)
	if err != nil {
		writeServiceError(w, err, "failed to list at-risk students")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// MyHistory handles GET /api/v1/attendance/my?student_id=&term_id=
func (h *Handler) MyHistory(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	studentID, ok := queryID(w, r, "student_id")
	if !ok {
		return
	}
	termID, ok := queryID32(w, r, "term_id")
	if !ok {
		return
	}
	history, err := h.service.MyHistory(r.Context(), actor, studentID, termID)
	if err != nil {
		writeServiceError(w, err, "failed to load attendance history")
		return
	}
	writeJSON(w, http.StatusOK, history)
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
	institutionID, ok := auth.InstitutionIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return Actor{}, false
	}
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return Actor{}, false
	}
	role, _ := auth.RoleSlugFromContext(r.Context())
	return Actor{InstitutionID: institutionID, UserID: userID, Role: role}, true
}

// queryID reads an optional positive id parameter.
func queryID(w http.ResponseWriter, r *http.Request, param string) (*int64, bool) {
	raw := r.URL.Query().Get(param)
	if raw == "" {
		return nil, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid %s parameter", param))
		return nil, false
	}
	return &id, true
}

// queryID32 reads an optional positive 32-bit id parameter.
func queryID32(w http.ResponseWriter, r *http.Request, param string) (*int32, bool) {
	raw := r.URL.Query().Get(param)
	if raw == "" {
		return nil, true
	}
	id, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid %s parameter", param))
		return nil, false
	}
	v := int32(id)
	return &v, true
}

// queryDate reads the optional date parameter as a calendar day, defaulting
// to the day it is now.
func queryDate(w http.ResponseWriter, r *http.Request, now time.Time) (time.Time, bool) {
	raw := r.URL.Query().Get("date")
	if raw == "" {
		raw = now.Format(dateLayout)
	}
	date, err := time.Parse(dateLayout, raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
		return time.Time{}, false
	}
	return date, true
}

func decodeBody(w http.ResponseWriter, r *http.Request, dest any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(dest); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	http.Error(w, fmt.Sprintf(`{"error":%q}`, msg), status)
}

// writeServiceError maps domain errors to responses; anything else stays internal.
func writeServiceError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, ErrSectionNotFound), errors.Is(err, ErrPeriodNotFound), errors.Is(err, ErrStudentNotFound),
		errors.Is(err, ErrTermNotFound), errors.Is(err, ErrNoHistory):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrNotAssigned):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrBreakPeriod), errors.Is(err, ErrStudentNotInSection), errors.Is(err, ErrDateOutsideTerm),
		errors.Is(err, ErrInvalidReference):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSectionClosed):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, fallback)
	}
}
