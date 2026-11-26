package timetable

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// nowFunc is the clock days are placed against; tests replace it.
var nowFunc = time.Now

const (
	maxBodyBytes    = 16 << 10
	maxPeriodNumber = 50
	maxSortOrder    = 1000
)

// RequireRole restricts a route to the given role slugs.
var RequireRole = httpx.RequireRole

// Handler exposes HTTP endpoints for the timetable domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new timetable HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// ListPeriods handles GET /api/v1/timetable/periods
func (h *Handler) ListPeriods(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	periods, err := h.service.ListBellSchedule(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list periods")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, periods)
}

// CreatePeriod handles POST /api/v1/timetable/periods
func (h *Handler) CreatePeriod(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreatePeriodRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	start, end, msg := normalizePeriod(&req)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	period, err := h.service.CreatePeriod(r.Context(), institutionID, req, start, end)
	if err != nil {
		writeServiceError(w, r, err, "failed to create period")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, period)
}

// UpdatePeriod handles PUT /api/v1/timetable/periods/{id}
func (h *Handler) UpdatePeriod(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	periodID, ok := pathID32(w, r, "id", "invalid period id")
	if !ok {
		return
	}
	var req CreatePeriodRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	start, end, msg := normalizePeriod(&req)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	period, err := h.service.UpdatePeriod(r.Context(), institutionID, periodID, req, start, end)
	if err != nil {
		writeServiceError(w, r, err, "failed to update period")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, period)
}

// DeletePeriod handles DELETE /api/v1/timetable/periods/{id}?force=true
func (h *Handler) DeletePeriod(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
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
			httpx.WriteError(w, http.StatusBadRequest, "invalid force parameter")
			return
		}
	}
	if err := h.service.DeletePeriod(r.Context(), institutionID, periodID, force); err != nil {
		writeServiceError(w, r, err, "failed to delete period")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DayTimetable handles GET /api/v1/timetable/day?date=&section_id=&teacher_id=
func (h *Handler) DayTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	now := nowFunc()
	date, ok := httpx.QueryDate(w, r, now)
	if !ok {
		return
	}
	sectionID, ok := httpx.QueryID(w, r, "section_id")
	if !ok {
		return
	}
	teacherID, ok := httpx.QueryID(w, r, "teacher_id")
	if !ok {
		return
	}
	if (sectionID == nil) == (teacherID == nil) {
		httpx.WriteError(w, http.StatusBadRequest, "exactly one of section_id and teacher_id is required")
		return
	}
	day, err := h.service.DayTimetable(r.Context(), institutionID, date, sectionID, teacherID, now)
	if err != nil {
		writeServiceError(w, r, err, "failed to load day timetable")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, day)
}

// MyDayTimetable handles GET /api/v1/timetable/my/day?date=&student_id=
func (h *Handler) MyDayTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	role, _ := auth.RoleSlugFromContext(r.Context())
	now := nowFunc()
	date, ok := httpx.QueryDate(w, r, now)
	if !ok {
		return
	}
	studentID, ok := httpx.QueryID(w, r, "student_id")
	if !ok {
		return
	}
	day, err := h.service.MyDayTimetable(r.Context(), institutionID, userID, role, date, studentID, now)
	if err != nil {
		writeServiceError(w, r, err, "failed to load your day")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, day)
}

// SectionTimetable handles GET /api/v1/timetable/section/{section_id}?term_id=
func (h *Handler) SectionTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := httpx.PathID(w, r, "section_id", 64, "invalid section id")
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	grid, err := h.service.SectionTimetable(r.Context(), institutionID, sectionID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load section timetable")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, grid)
}

// TeacherTimetable handles GET /api/v1/timetable/teacher/{teacher_id}?term_id=
func (h *Handler) TeacherTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	teacherID, ok := httpx.PathID(w, r, "teacher_id", 64, "invalid teacher id")
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	grid, err := h.service.TeacherTimetable(r.Context(), institutionID, teacherID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load teacher timetable")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, grid)
}

// MyTimetable handles GET /api/v1/timetable/my?term_id=&student_id=
func (h *Handler) MyTimetable(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	role, _ := auth.RoleSlugFromContext(r.Context())
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	studentID, ok := httpx.QueryID(w, r, "student_id")
	if !ok {
		return
	}
	grid, err := h.service.MyTimetable(r.Context(), institutionID, userID, role, termID, studentID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load your timetable")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, grid)
}

// CheckConflict handles POST /api/v1/timetable/check-conflict
func (h *Handler) CheckConflict(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CheckConflictRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeConflictCheck(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	result, err := h.service.CheckConflict(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to check conflicts")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// CreateSlot handles POST /api/v1/timetable/slots
func (h *Handler) CreateSlot(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateSlotRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeSlot(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	slot, err := h.service.CreateSlot(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to schedule class")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, slot)
}

// UpdateSlot handles PUT /api/v1/timetable/slots/{id}
func (h *Handler) UpdateSlot(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	slotID, ok := httpx.PathID(w, r, "id", 64, "invalid slot id")
	if !ok {
		return
	}
	var req CreateSlotRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeSlot(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	slot, err := h.service.UpdateSlot(r.Context(), institutionID, slotID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to reschedule class")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, slot)
}

// DeleteSlot handles DELETE /api/v1/timetable/slots/{id}
func (h *Handler) DeleteSlot(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	slotID, ok := httpx.PathID(w, r, "id", 64, "invalid slot id")
	if !ok {
		return
	}
	if err := h.service.DeleteSlot(r.Context(), institutionID, slotID); err != nil {
		writeServiceError(w, r, err, "failed to delete slot")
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

func pathID32(w http.ResponseWriter, r *http.Request, param, invalidMsg string) (int32, bool) {
	id, ok := httpx.PathID(w, r, param, 32, invalidMsg)
	return int32(id), ok
}

// writeServiceError maps domain errors to responses; anything else stays internal.
// Double bookings found up front carry the slots they collide with, and
// refused period changes the number of classes in the way.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var conflict *ConflictError
	if errors.As(err, &conflict) {
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{"error": conflict.Error(), "conflicts": conflict.Conflicts})
		return
	}
	var inUse *PeriodInUseError
	if errors.As(err, &inUse) {
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{"error": inUse.Error(), "scheduled_classes": inUse.ScheduledClasses})
		return
	}
	switch {
	case errors.Is(err, ErrSlotNotFound), errors.Is(err, ErrPeriodNotFound), errors.Is(err, ErrSectionNotFound), errors.Is(err, ErrTeacherNotFound),
		errors.Is(err, ErrTermNotFound), errors.Is(err, ErrNoTimetable):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInvalidReference), errors.Is(err, ErrBreakPeriod):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSectionBusy), errors.Is(err, ErrTeacherBusy), errors.Is(err, ErrRoomBusy),
		errors.Is(err, ErrSectionClosed), errors.Is(err, ErrCourseArchived),
		errors.Is(err, ErrPeriodNumberTaken), errors.Is(err, ErrPeriodOverlap):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.ServerError(w, r, err, fallback)
	}
}
