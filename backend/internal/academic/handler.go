package academic

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

const maxBodyBytes = 16 << 10

// RequireAdmin restricts a route to administrators.
var RequireAdmin = httpx.RequireRole("admin")

// Handler exposes HTTP endpoints for the academic domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new academic HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// ListTerms handles GET /api/v1/academics/terms
func (h *Handler) ListTerms(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	terms, err := h.service.ListTerms(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list terms")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, terms)
}

// CreateTerm handles POST /api/v1/academics/terms
func (h *Handler) CreateTerm(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateTermRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	start, end, msg := normalizeTerm(&req)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	term, err := h.service.CreateTerm(r.Context(), institutionID, req, start, end)
	if err != nil {
		writeServiceError(w, r, err, "failed to create term")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, term)
}

// SetCurrentTerm handles POST /api/v1/academics/terms/{id}/set-current
func (h *Handler) SetCurrentTerm(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	termID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || termID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid term id")
		return
	}
	term, err := h.service.SetCurrentTerm(r.Context(), institutionID, int32(termID))
	if err != nil {
		writeServiceError(w, r, err, "failed to set current term")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, term)
}

// ListGrades handles GET /api/v1/academics/grades
func (h *Handler) ListGrades(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	grades, err := h.service.ListGrades(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list grades")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, grades)
}

// CreateGrade handles POST /api/v1/academics/grades
func (h *Handler) CreateGrade(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateGradeRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeGrade(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	grade, err := h.service.CreateGrade(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to create grade")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, grade)
}

// UpdateGrade handles PUT /api/v1/academics/grades/{id}
func (h *Handler) UpdateGrade(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	gradeID, ok := httpx.PathID(w, r, "id", 32, "invalid grade id")
	if !ok {
		return
	}
	var req UpdateGradeRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeGrade(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	grade, err := h.service.UpdateGrade(r.Context(), institutionID, int32(gradeID), req)
	if err != nil {
		writeServiceError(w, r, err, "failed to update grade")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, grade)
}

// DeleteGrade handles DELETE /api/v1/academics/grades/{id}?force=true|false
func (h *Handler) DeleteGrade(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	gradeID, ok := httpx.PathID(w, r, "id", 32, "invalid grade id")
	if !ok {
		return
	}
	force, ok := forceFromQuery(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteGrade(r.Context(), institutionID, int32(gradeID), force); err != nil {
		writeServiceError(w, r, err, "failed to delete grade")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListSections handles GET /api/v1/academics/sections
func (h *Handler) ListSections(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	sections, err := h.service.ListSections(r.Context(), institutionID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list sections")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sections)
}

// CreateSection handles POST /api/v1/academics/sections
func (h *Handler) CreateSection(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateSectionRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeSection(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	section, err := h.service.CreateSection(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to create section")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, section)
}

// UpdateSection handles PUT /api/v1/academics/sections/{id}
func (h *Handler) UpdateSection(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := httpx.PathID(w, r, "id", 64, "invalid section id")
	if !ok {
		return
	}
	var req UpdateSectionRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeSectionUpdate(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	section, err := h.service.UpdateSection(r.Context(), institutionID, sectionID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to update section")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, section)
}

// DeleteSection handles DELETE /api/v1/academics/sections/{id}?force=true|false
func (h *Handler) DeleteSection(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := httpx.PathID(w, r, "id", 64, "invalid section id")
	if !ok {
		return
	}
	force, ok := forceFromQuery(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteSection(r.Context(), institutionID, sectionID, force); err != nil {
		writeServiceError(w, r, err, "failed to delete section")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListTeachers handles GET /api/v1/academics/teachers
func (h *Handler) ListTeachers(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	teachers, err := h.service.ListTeachers(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list teachers")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, teachers)
}

// Overview handles GET /api/v1/academics/overview
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	overview, err := h.service.Overview(r.Context(), institutionID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load academic overview")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, overview)
}

func forceFromQuery(w http.ResponseWriter, r *http.Request) (bool, bool) {
	raw := r.URL.Query().Get("force")
	if raw == "" {
		return false, true
	}
	force, err := strconv.ParseBool(raw)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid force parameter")
		return false, false
	}
	return force, true
}

// writeServiceError maps domain errors to responses; anything else stays internal.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "record not found")
	case errors.Is(err, ErrGradeHasSections), errors.Is(err, ErrSectionHasEnrolments), errors.Is(err, ErrSectionHasAssessments):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrArchivedTerm):
		httpx.WriteError(w, http.StatusConflict, "archived terms cannot be changed")
	case errors.Is(err, ErrConflict):
		httpx.WriteError(w, http.StatusConflict, "a record with this code, order or section name already exists")
	case errors.Is(err, ErrInvalidReference):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	default:
		httpx.ServerError(w, r, err, fallback)
	}
}

// normalizeTerm trims the request, applies defaults and returns the parsed dates or the first problem found.
func normalizeTerm(req *CreateTermRequest) (start, end pgtype.Date, msg string) {
	req.Name = strings.TrimSpace(req.Name)
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	if req.Status == "" {
		req.Status = "active"
	}

	startDate, startErr := time.Parse(dateLayout, req.StartDate)
	endDate, endErr := time.Parse(dateLayout, req.EndDate)
	switch {
	case req.Name == "" || len(req.Name) > 100:
		msg = "name is required and must be at most 100 characters"
	case req.Code == "" || len(req.Code) > 50:
		msg = "code is required and must be at most 50 characters"
	case startErr != nil || endErr != nil:
		msg = "start_date and end_date must be YYYY-MM-DD"
	case !endDate.After(startDate):
		msg = "end_date must be after start_date"
	case req.Status != "active" && req.Status != "upcoming" && req.Status != "archived":
		msg = "status is invalid"
	case req.IsCurrent && req.Status == "archived":
		msg = "an archived term cannot be current"
	}
	if msg != "" {
		return start, end, msg
	}
	// A current term is in progress by definition, as set-current also enforces
	if req.IsCurrent {
		req.Status = "active"
	}
	return pgtype.Date{Time: startDate, Valid: true}, pgtype.Date{Time: endDate, Valid: true}, ""
}

// normalizeGrade trims the request, applies defaults and returns the first problem found.
func normalizeGrade(req *CreateGradeRequest) string {
	req.Name = strings.TrimSpace(req.Name)
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Curriculum = strings.TrimSpace(req.Curriculum)
	req.Description = strings.TrimSpace(req.Description)
	if req.Curriculum == "" {
		req.Curriculum = "General"
	}

	switch {
	case req.Name == "" || len(req.Name) > 100:
		return "name is required and must be at most 100 characters"
	case req.Code == "" || len(req.Code) > 50:
		return "code is required and must be at most 50 characters"
	case req.LevelOrder < 1:
		return "level_order must be at least 1"
	case len(req.Curriculum) > 100:
		return "curriculum must be at most 100 characters"
	}
	return ""
}

// normalizeSection trims the request, applies defaults and returns the first problem found.
func normalizeSection(req *CreateSectionRequest) string {
	req.Name = strings.TrimSpace(req.Name)
	req.SectionName = strings.TrimSpace(req.SectionName)
	req.RoomNumber = strings.TrimSpace(req.RoomNumber)
	if req.SectionName == "" {
		req.SectionName = "A"
	}
	if req.Capacity == 0 {
		req.Capacity = 40
	}
	if req.Status == "" {
		req.Status = "active"
	}

	switch {
	case req.AcademicTermID <= 0:
		return "academic_term_id is required"
	case req.GradeID <= 0:
		return "grade_id is required"
	case len(req.SectionName) > 50:
		return "section_name must be at most 50 characters"
	case len(req.RoomNumber) > 50:
		return "room_number must be at most 50 characters"
	case req.Capacity < 1:
		return "capacity must be at least 1"
	case req.Status != "active" && req.Status != "archived":
		return "status is invalid"
	}
	return ""
}

// normalizeSectionUpdate trims the request, applies defaults and returns the first problem found.
func normalizeSectionUpdate(req *UpdateSectionRequest) string {
	req.SectionName = strings.TrimSpace(req.SectionName)
	req.RoomNumber = strings.TrimSpace(req.RoomNumber)
	if req.Capacity == 0 {
		req.Capacity = 40
	}
	if req.Status == "" {
		req.Status = "active"
	}

	switch {
	case req.SectionName == "" || len(req.SectionName) > 50:
		return "section_name is required and must be at most 50 characters"
	case len(req.RoomNumber) > 50:
		return "room_number must be at most 50 characters"
	case req.Capacity < 1:
		return "capacity must be at least 1"
	case req.Status != "active" && req.Status != "archived":
		return "status is invalid"
	}
	return ""
}
