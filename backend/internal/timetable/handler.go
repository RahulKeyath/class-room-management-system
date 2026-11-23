package timetable

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
)

// nowFunc is the clock days are placed against; tests replace it.
var nowFunc = time.Now

const (
	maxBodyBytes    = 16 << 10
	maxPeriodNumber = 50
	maxSortOrder    = 1000
)

// Handler exposes HTTP endpoints for the timetable domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new timetable HTTP handler.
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

// ListPeriods handles GET /api/v1/timetable/periods
func (h *Handler) ListPeriods(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	periods, err := h.service.ListBellSchedule(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, err, "failed to list periods")
		return
	}
	writeJSON(w, http.StatusOK, periods)
}

// CreatePeriod handles POST /api/v1/timetable/periods
func (h *Handler) CreatePeriod(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreatePeriodRequest
	if !decodeBody(w, r, &req) {
		return
	}
	start, end, msg := normalizePeriod(&req)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	period, err := h.service.CreatePeriod(r.Context(), institutionID, req, start, end)
	if err != nil {
		writeServiceError(w, err, "failed to create period")
		return
	}
	writeJSON(w, http.StatusCreated, period)
}

// UpdatePeriod handles PUT /api/v1/timetable/periods/{id}
func (h *Handler) UpdatePeriod(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	periodID, ok := pathID32(w, r, "id", "invalid period id")
	if !ok {
		return
	}
	var req CreatePeriodRequest
	if !decodeBody(w, r, &req) {
		return
	}
	start, end, msg := normalizePeriod(&req)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	period, err := h.service.UpdatePeriod(r.Context(), institutionID, periodID, req, start, end)
	if err != nil {
		writeServiceError(w, err, "failed to update period")
		return
	}
	writeJSON(w, http.StatusOK, period)
}

// DeletePeriod handles DELETE /api/v1/timetable/periods/{id}?force=true
func (h *Handler) DeletePeriod(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	periodID, ok := pathID32(w, r, "id", "invalid period id")
	if !ok {
		return
	}
	force := false
	if raw := r.URL.Query().Get("force"); raw != "" {
		var err error
		if force, err = strconv.ParseBool(raw); err != nil {
			writeError(w, http.StatusBadRequest, "invalid force parameter")
			return
		}
	}
	if err := h.service.DeletePeriod(r.Context(), institutionID, periodID, force); err != nil {
		writeServiceError(w, err, "failed to delete period")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DayTimetable handles GET /api/v1/timetable/day?date=&section_id=&teacher_id=
func (h *Handler) DayTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	now := nowFunc()
	date, ok := queryDate(w, r, now)
	if !ok {
		return
	}
	sectionID, ok := queryID(w, r, "section_id")
	if !ok {
		return
	}
	teacherID, ok := queryID(w, r, "teacher_id")
	if !ok {
		return
	}
	if (sectionID == nil) == (teacherID == nil) {
		writeError(w, http.StatusBadRequest, "exactly one of section_id and teacher_id is required")
		return
	}
	day, err := h.service.DayTimetable(r.Context(), institutionID, date, sectionID, teacherID, now)
	if err != nil {
		writeServiceError(w, err, "failed to load day timetable")
		return
	}
	writeJSON(w, http.StatusOK, day)
}

// MyDayTimetable handles GET /api/v1/timetable/my/day?date=&student_id=
func (h *Handler) MyDayTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	role, _ := auth.RoleSlugFromContext(r.Context())
	now := nowFunc()
	date, ok := queryDate(w, r, now)
	if !ok {
		return
	}
	studentID, ok := queryID(w, r, "student_id")
	if !ok {
		return
	}
	day, err := h.service.MyDayTimetable(r.Context(), institutionID, userID, role, date, studentID, now)
	if err != nil {
		writeServiceError(w, err, "failed to load your day")
		return
	}
	writeJSON(w, http.StatusOK, day)
}

// SectionTimetable handles GET /api/v1/timetable/section/{section_id}?term_id=
func (h *Handler) SectionTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := pathID(w, r, "section_id", "invalid section id")
	if !ok {
		return
	}
	termID, ok := queryTermID(w, r)
	if !ok {
		return
	}
	grid, err := h.service.SectionTimetable(r.Context(), institutionID, sectionID, termID)
	if err != nil {
		writeServiceError(w, err, "failed to load section timetable")
		return
	}
	writeJSON(w, http.StatusOK, grid)
}

// TeacherTimetable handles GET /api/v1/timetable/teacher/{teacher_id}?term_id=
func (h *Handler) TeacherTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	teacherID, ok := pathID(w, r, "teacher_id", "invalid teacher id")
	if !ok {
		return
	}
	termID, ok := queryTermID(w, r)
	if !ok {
		return
	}
	grid, err := h.service.TeacherTimetable(r.Context(), institutionID, teacherID, termID)
	if err != nil {
		writeServiceError(w, err, "failed to load teacher timetable")
		return
	}
	writeJSON(w, http.StatusOK, grid)
}

// MyTimetable handles GET /api/v1/timetable/my?term_id=&student_id=
func (h *Handler) MyTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	role, _ := auth.RoleSlugFromContext(r.Context())
	termID, ok := queryTermID(w, r)
	if !ok {
		return
	}
	studentID, ok := queryID(w, r, "student_id")
	if !ok {
		return
	}
	grid, err := h.service.MyTimetable(r.Context(), institutionID, userID, role, termID, studentID)
	if err != nil {
		writeServiceError(w, err, "failed to load your timetable")
		return
	}
	writeJSON(w, http.StatusOK, grid)
}

// CheckConflict handles POST /api/v1/timetable/check-conflict
func (h *Handler) CheckConflict(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CheckConflictRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeConflictCheck(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	result, err := h.service.CheckConflict(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, err, "failed to check conflicts")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// CreateSlot handles POST /api/v1/timetable/slots
func (h *Handler) CreateSlot(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateSlotRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeSlot(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	slot, err := h.service.CreateSlot(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, err, "failed to schedule class")
		return
	}
	writeJSON(w, http.StatusCreated, slot)
}

// UpdateSlot handles PUT /api/v1/timetable/slots/{id}
func (h *Handler) UpdateSlot(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	slotID, ok := pathID(w, r, "id", "invalid slot id")
	if !ok {
		return
	}
	var req CreateSlotRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeSlot(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	slot, err := h.service.UpdateSlot(r.Context(), institutionID, slotID, req)
	if err != nil {
		writeServiceError(w, err, "failed to reschedule class")
		return
	}
	writeJSON(w, http.StatusOK, slot)
}

// DeleteSlot handles DELETE /api/v1/timetable/slots/{id}
func (h *Handler) DeleteSlot(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	slotID, ok := pathID(w, r, "id", "invalid slot id")
	if !ok {
		return
	}
	if err := h.service.DeleteSlot(r.Context(), institutionID, slotID); err != nil {
		writeServiceError(w, err, "failed to delete slot")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// normalizePeriod trims the period, defaults its sort order to its number and
// returns its parsed times or the first problem found.
func normalizePeriod(req *CreatePeriodRequest) (start, end pgtype.Time, msg string) {
	req.Name = strings.TrimSpace(req.Name)
	req.StartTime = strings.TrimSpace(req.StartTime)
	req.EndTime = strings.TrimSpace(req.EndTime)
	if req.SortOrder == nil {
		order := req.PeriodNumber
		req.SortOrder = &order
	}

	switch {
	case req.Name == "" || len(req.Name) > 50:
		return start, end, "name is required and must be at most 50 characters"
	case req.PeriodNumber < 1 || req.PeriodNumber > maxPeriodNumber:
		return start, end, fmt.Sprintf("period_number must be between 1 and %d", maxPeriodNumber)
	case *req.SortOrder < 0 || *req.SortOrder > maxSortOrder:
		return start, end, fmt.Sprintf("sort_order must be between 0 and %d", maxSortOrder)
	}
	start, err := parseClock(req.StartTime)
	if err != nil {
		return start, end, "start_time must be HH:MM"
	}
	end, err = parseClock(req.EndTime)
	if err != nil {
		return start, end, "end_time must be HH:MM"
	}
	if end.Microseconds <= start.Microseconds {
		return start, end, "end_time must be after start_time"
	}
	return start, end, ""
}

// normalizeSlot trims the room and returns the first problem found.
func normalizeSlot(req *CreateSlotRequest) string {
	req.RoomNumber = strings.TrimSpace(req.RoomNumber)
	switch {
	case req.SectionID <= 0:
		return "section_id is required"
	case req.AcademicTermID != nil && *req.AcademicTermID <= 0:
		return "academic_term_id is invalid"
	case req.DayOfWeek < 1 || req.DayOfWeek > 7:
		return "day_of_week must be between 1 (Monday) and 7 (Sunday)"
	case req.PeriodID <= 0:
		return "period_id is required"
	case req.CourseID <= 0:
		return "course_id is required"
	case req.TeacherID <= 0:
		return "teacher_id is required"
	case len(req.RoomNumber) > 50:
		return "room_number must be at most 50 characters"
	}
	return ""
}

// normalizeConflictCheck trims the room and returns the first problem found.
// The teacher and room are optional, since they are checked as they are chosen.
func normalizeConflictCheck(req *CheckConflictRequest) string {
	req.RoomNumber = strings.TrimSpace(req.RoomNumber)
	switch {
	case req.SectionID <= 0:
		return "section_id is required"
	case req.DayOfWeek < 1 || req.DayOfWeek > 7:
		return "day_of_week must be between 1 (Monday) and 7 (Sunday)"
	case req.PeriodID <= 0:
		return "period_id is required"
	case req.TeacherID < 0:
		return "teacher_id is invalid"
	case len(req.RoomNumber) > 50:
		return "room_number must be at most 50 characters"
	case req.ExcludeSlotID != nil && *req.ExcludeSlotID <= 0:
		return "exclude_slot_id is invalid"
	}
	return ""
}

// queryTermID reads the optional term_id parameter.
func queryTermID(w http.ResponseWriter, r *http.Request) (*int32, bool) {
	raw := r.URL.Query().Get("term_id")
	if raw == "" {
		return nil, true
	}
	id, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid term_id parameter")
		return nil, false
	}
	termID := int32(id)
	return &termID, true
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

func institutionIDFrom(w http.ResponseWriter, r *http.Request) (int32, bool) {
	id, ok := auth.InstitutionIDFromContext(r.Context())
	if !ok {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
	}
	return id, ok
}

func pathID(w http.ResponseWriter, r *http.Request, param, invalidMsg string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, param), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, invalidMsg)
		return 0, false
	}
	return id, true
}

func pathID32(w http.ResponseWriter, r *http.Request, param, invalidMsg string) (int32, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, param), 10, 32)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, invalidMsg)
		return 0, false
	}
	return int32(id), true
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
// Double bookings found up front carry the slots they collide with, and
// refused period changes the number of classes in the way.
func writeServiceError(w http.ResponseWriter, err error, fallback string) {
	var conflict *ConflictError
	if errors.As(err, &conflict) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": conflict.Error(), "conflicts": conflict.Conflicts})
		return
	}
	var inUse *PeriodInUseError
	if errors.As(err, &inUse) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": inUse.Error(), "scheduled_classes": inUse.ScheduledClasses})
		return
	}
	switch {
	case errors.Is(err, ErrSlotNotFound), errors.Is(err, ErrPeriodNotFound), errors.Is(err, ErrSectionNotFound), errors.Is(err, ErrTeacherNotFound),
		errors.Is(err, ErrTermNotFound), errors.Is(err, ErrNoTimetable):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInvalidReference), errors.Is(err, ErrBreakPeriod):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSectionBusy), errors.Is(err, ErrTeacherBusy), errors.Is(err, ErrRoomBusy),
		errors.Is(err, ErrSectionClosed), errors.Is(err, ErrCourseArchived),
		errors.Is(err, ErrPeriodNumberTaken), errors.Is(err, ErrPeriodOverlap):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, fallback)
	}
}
