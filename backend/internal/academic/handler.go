package academic

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
)

const maxBodyBytes = 16 << 10

// Handler exposes HTTP endpoints for the academic domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new academic HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// RequireAdmin restricts a route to institution administrators.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slug, _ := auth.RoleSlugFromContext(r.Context()); slug != "admin" {
			http.Error(w, `{"error":"administrator access required"}`, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ListTerms handles GET /api/v1/academics/terms
func (h *Handler) ListTerms(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	terms, err := h.service.ListTerms(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, err, "failed to list terms")
		return
	}
	writeJSON(w, http.StatusOK, terms)
}

// CreateTerm handles POST /api/v1/academics/terms
func (h *Handler) CreateTerm(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateTermRequest
	if !decodeBody(w, r, &req) {
		return
	}
	start, end, msg := normalizeTerm(&req)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	term, err := h.service.CreateTerm(r.Context(), institutionID, req, start, end)
	if err != nil {
		writeServiceError(w, err, "failed to create term")
		return
	}
	writeJSON(w, http.StatusCreated, term)
}

// SetCurrentTerm handles POST /api/v1/academics/terms/{id}/set-current
func (h *Handler) SetCurrentTerm(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	termID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || termID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid term id")
		return
	}
	term, err := h.service.SetCurrentTerm(r.Context(), institutionID, int32(termID))
	if err != nil {
		writeServiceError(w, err, "failed to set current term")
		return
	}
	writeJSON(w, http.StatusOK, term)
}

// ListGrades handles GET /api/v1/academics/grades
func (h *Handler) ListGrades(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	grades, err := h.service.ListGrades(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, err, "failed to list grades")
		return
	}
	writeJSON(w, http.StatusOK, grades)
}

// CreateGrade handles POST /api/v1/academics/grades
func (h *Handler) CreateGrade(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateGradeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeGrade(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	grade, err := h.service.CreateGrade(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, err, "failed to create grade")
		return
	}
	writeJSON(w, http.StatusCreated, grade)
}

// UpdateGrade handles PUT /api/v1/academics/grades/{id}
func (h *Handler) UpdateGrade(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	gradeID, ok := pathID(w, r, 32, "invalid grade id")
	if !ok {
		return
	}
	var req UpdateGradeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeGrade(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	grade, err := h.service.UpdateGrade(r.Context(), institutionID, int32(gradeID), req)
	if err != nil {
		writeServiceError(w, err, "failed to update grade")
		return
	}
	writeJSON(w, http.StatusOK, grade)
}

// DeleteGrade handles DELETE /api/v1/academics/grades/{id}?force=true|false
func (h *Handler) DeleteGrade(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	gradeID, ok := pathID(w, r, 32, "invalid grade id")
	if !ok {
		return
	}
	force, ok := forceFromQuery(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteGrade(r.Context(), institutionID, int32(gradeID), force); err != nil {
		writeServiceError(w, err, "failed to delete grade")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListSections handles GET /api/v1/academics/sections
func (h *Handler) ListSections(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	termID, ok := termIDFromQuery(w, r)
	if !ok {
		return
	}
	sections, err := h.service.ListSections(r.Context(), institutionID, termID)
	if err != nil {
		writeServiceError(w, err, "failed to list sections")
		return
	}
	writeJSON(w, http.StatusOK, sections)
}

// CreateSection handles POST /api/v1/academics/sections
func (h *Handler) CreateSection(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateSectionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeSection(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	section, err := h.service.CreateSection(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, err, "failed to create section")
		return
	}
	writeJSON(w, http.StatusCreated, section)
}

// UpdateSection handles PUT /api/v1/academics/sections/{id}
func (h *Handler) UpdateSection(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := pathID(w, r, 64, "invalid section id")
	if !ok {
		return
	}
	var req UpdateSectionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeSectionUpdate(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	section, err := h.service.UpdateSection(r.Context(), institutionID, sectionID, req)
	if err != nil {
		writeServiceError(w, err, "failed to update section")
		return
	}
	writeJSON(w, http.StatusOK, section)
}

// DeleteSection handles DELETE /api/v1/academics/sections/{id}?force=true|false
func (h *Handler) DeleteSection(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := pathID(w, r, 64, "invalid section id")
	if !ok {
		return
	}
	force, ok := forceFromQuery(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteSection(r.Context(), institutionID, sectionID, force); err != nil {
		writeServiceError(w, err, "failed to delete section")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListTeachers handles GET /api/v1/academics/teachers
func (h *Handler) ListTeachers(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	teachers, err := h.service.ListTeachers(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, err, "failed to list teachers")
		return
	}
	writeJSON(w, http.StatusOK, teachers)
}

// Overview handles GET /api/v1/academics/overview
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	termID, ok := termIDFromQuery(w, r)
	if !ok {
		return
	}
	overview, err := h.service.Overview(r.Context(), institutionID, termID)
	if err != nil {
		writeServiceError(w, err, "failed to load academic overview")
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func institutionIDFrom(w http.ResponseWriter, r *http.Request) (int32, bool) {
	id, ok := auth.InstitutionIDFromContext(r.Context())
	if !ok {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
	}
	return id, ok
}

func termIDFromQuery(w http.ResponseWriter, r *http.Request) (*int32, bool) {
	raw := r.URL.Query().Get("term_id")
	if raw == "" {
		return nil, true
	}
	parsed, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || parsed <= 0 {
		writeError(w, http.StatusBadRequest, "invalid term_id parameter")
		return nil, false
	}
	id := int32(parsed)
	return &id, true
}

// pathID parses the positive {id} URL parameter within the given bit size.
func pathID(w http.ResponseWriter, r *http.Request, bitSize int, msg string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, bitSize)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, msg)
		return 0, false
	}
	return id, true
}

func forceFromQuery(w http.ResponseWriter, r *http.Request) (bool, bool) {
	raw := r.URL.Query().Get("force")
	if raw == "" {
		return false, true
	}
	force, err := strconv.ParseBool(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid force parameter")
		return false, false
	}
	return force, true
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
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "record not found")
	case errors.Is(err, ErrGradeHasSections), errors.Is(err, ErrSectionHasEnrolments):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrArchivedTerm):
		writeError(w, http.StatusConflict, "archived terms cannot be changed")
	case errors.Is(err, ErrConflict):
		writeError(w, http.StatusConflict, "a record with this code, order or section name already exists")
	case errors.Is(err, ErrInvalidReference):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, fallback)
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
