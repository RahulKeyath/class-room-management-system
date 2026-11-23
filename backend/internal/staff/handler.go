package staff

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
)

const (
	maxBodyBytes          = 16 << 10
	defaultLimit          = 20
	maxLimit              = 100
	defaultPeriodsPerWeek = 4
	maxPeriodsPerWeek     = 30
	minCredits            = 0.5
	maxCredits            = 20
)

var (
	staffStatuses   = []string{"active", "on_leave", "resigned", "retired"}
	employmentTypes = []string{"full_time", "part_time", "contract", "visiting"}
	staffRoles      = []string{roleTeacher, roleStaff}
	courseStatuses  = []string{"active", "archived"}

	likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
)

// Handler exposes HTTP endpoints for the staff and course domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new staff HTTP handler.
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

// List handles GET /api/v1/staff?q=&department_id=&status=&employment_type=&page=&limit=
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	filter, msg := parseListFilter(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	staff, err := h.service.ListStaff(r.Context(), institutionID, filter)
	if err != nil {
		writeServiceError(w, err, "failed to list staff")
		return
	}
	writeJSON(w, http.StatusOK, staff)
}

// Stats handles GET /api/v1/staff/stats
func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	stats, err := h.service.Stats(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, err, "failed to load staff statistics")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// Get handles GET /api/v1/staff/{id}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	staffID, ok := pathID(w, r, "id", "invalid staff id")
	if !ok {
		return
	}
	profile, err := h.service.GetProfile(r.Context(), institutionID, staffID)
	if err != nil {
		writeServiceError(w, err, "failed to load staff member")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

// Create handles POST /api/v1/staff
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateStaffRequest
	if !decodeBody(w, r, &req) {
		return
	}
	joiningDate, msg := normalizeCreate(&req, today())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	profile, err := h.service.CreateStaff(r.Context(), institutionID, req, joiningDate)
	if err != nil {
		writeServiceError(w, err, "failed to onboard staff member")
		return
	}
	writeJSON(w, http.StatusCreated, profile)
}

// Update handles PUT /api/v1/staff/{id}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	staffID, ok := pathID(w, r, "id", "invalid staff id")
	if !ok {
		return
	}
	var req UpdateStaffRequest
	if !decodeBody(w, r, &req) {
		return
	}
	joiningDate, msg := normalizeStaff(&req, today())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	profile, err := h.service.UpdateStaff(r.Context(), institutionID, staffID, req, joiningDate)
	if err != nil {
		writeServiceError(w, err, "failed to update staff member")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

// ListCourses handles GET /api/v1/staff/{id}/courses
func (h *Handler) ListCourses(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	staffID, ok := pathID(w, r, "id", "invalid staff id")
	if !ok {
		return
	}
	courses, err := h.service.ListTeacherCourses(r.Context(), institutionID, staffID)
	if err != nil {
		writeServiceError(w, err, "failed to list courses")
		return
	}
	writeJSON(w, http.StatusOK, courses)
}

// AssignCourse handles POST /api/v1/staff/{id}/courses
func (h *Handler) AssignCourse(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	staffID, ok := pathID(w, r, "id", "invalid staff id")
	if !ok {
		return
	}
	var req AssignCourseRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeAssignment(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	assignment, err := h.service.AssignCourse(r.Context(), institutionID, staffID, req)
	if err != nil {
		writeServiceError(w, err, "failed to assign course")
		return
	}
	writeJSON(w, http.StatusCreated, assignment)
}

// RemoveCourse handles DELETE /api/v1/staff/courses/{assignment_id}
func (h *Handler) RemoveCourse(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	assignmentID, ok := pathID(w, r, "assignment_id", "invalid assignment id")
	if !ok {
		return
	}
	if err := h.service.RemoveCourseAssignment(r.Context(), institutionID, assignmentID); err != nil {
		writeServiceError(w, err, "failed to remove course assignment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListCatalog handles GET /api/v1/courses
func (h *Handler) ListCatalog(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	courses, err := h.service.ListCourses(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, err, "failed to list courses")
		return
	}
	writeJSON(w, http.StatusOK, courses)
}

// CreateCatalogCourse handles POST /api/v1/courses
func (h *Handler) CreateCatalogCourse(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateCourseRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeCourse(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	course, err := h.service.CreateCourse(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, err, "failed to create course")
		return
	}
	writeJSON(w, http.StatusCreated, course)
}

// parseListFilter reads the directory filters and pagination from the query string.
func parseListFilter(r *http.Request) (ListFilter, string) {
	query := r.URL.Query()
	filter := ListFilter{Page: 1, Limit: defaultLimit}

	if raw := query.Get("department_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || id <= 0 {
			return filter, "invalid department_id parameter"
		}
		departmentID := int32(id)
		filter.DepartmentID = &departmentID
	}
	if raw := strings.ToLower(strings.TrimSpace(query.Get("status"))); raw != "" && raw != "all" {
		if !slices.Contains(staffStatuses, raw) {
			return filter, "invalid status parameter"
		}
		filter.Status = &raw
	}
	if raw := strings.ToLower(strings.TrimSpace(query.Get("employment_type"))); raw != "" && raw != "all" {
		if !slices.Contains(employmentTypes, raw) {
			return filter, "invalid employment_type parameter"
		}
		filter.EmploymentType = &raw
	}
	if raw := strings.TrimSpace(query.Get("q")); raw != "" {
		if len(raw) > 100 {
			return filter, "search must be at most 100 characters"
		}
		search := likeEscaper.Replace(raw)
		filter.Search = &search
	}
	if raw := query.Get("page"); raw != "" {
		page, err := strconv.ParseInt(raw, 10, 32)
		// Bounded so the offset cannot overflow
		if err != nil || page < 1 || page > 100_000 {
			return filter, "invalid page parameter"
		}
		filter.Page = int32(page)
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || limit < 1 || limit > maxLimit {
			return filter, fmt.Sprintf("limit must be between 1 and %d", maxLimit)
		}
		filter.Limit = int32(limit)
	}
	return filter, ""
}

// normalizeStaff trims the staff details, applies defaults and returns the parsed
// joining date, which is invalid when none was given, or the first problem found.
func normalizeStaff(req *StaffFields, now time.Time) (joiningDate pgtype.Date, msg string) {
	req.FullName = strings.TrimSpace(req.FullName)
	req.EmployeeID = strings.ToUpper(strings.TrimSpace(req.EmployeeID))
	req.Designation = strings.TrimSpace(req.Designation)
	req.Qualification = strings.TrimSpace(req.Qualification)
	req.Specialization = strings.TrimSpace(req.Specialization)
	req.JoiningDate = strings.TrimSpace(req.JoiningDate)
	req.EmploymentType = strings.ToLower(strings.TrimSpace(req.EmploymentType))
	req.Phone = strings.TrimSpace(req.Phone)
	req.EmergencyContact = strings.TrimSpace(req.EmergencyContact)
	req.Address = strings.TrimSpace(req.Address)
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))
	if req.Designation == "" {
		req.Designation = "Faculty Member"
	}
	if req.EmploymentType == "" {
		req.EmploymentType = "full_time"
	}
	if req.Status == "" {
		req.Status = "active"
	}

	switch {
	case req.FullName == "" || len(req.FullName) > 150:
		return joiningDate, "full_name is required and must be at most 150 characters"
	case req.EmployeeID == "" || len(req.EmployeeID) > 50:
		return joiningDate, "employee_id is required and must be at most 50 characters"
	case len(req.Designation) > 100:
		return joiningDate, "designation must be at most 100 characters"
	case len(req.Qualification) > 255:
		return joiningDate, "qualification must be at most 255 characters"
	case len(req.Specialization) > 255:
		return joiningDate, "specialization must be at most 255 characters"
	case req.DepartmentID != nil && *req.DepartmentID <= 0:
		return joiningDate, "department_id is invalid"
	case !slices.Contains(employmentTypes, req.EmploymentType):
		return joiningDate, "employment_type must be one of " + strings.Join(employmentTypes, ", ")
	case req.Phone != "" && !validPhone(req.Phone):
		return joiningDate, "phone must be a valid phone number"
	case req.EmergencyContact != "" && !validPhone(req.EmergencyContact):
		return joiningDate, "emergency_contact must be a valid phone number"
	case len(req.Address) > 500:
		return joiningDate, "address must be at most 500 characters"
	case !slices.Contains(staffStatuses, req.Status):
		return joiningDate, "status must be one of " + strings.Join(staffStatuses, ", ")
	}

	if req.JoiningDate != "" {
		parsed, err := time.Parse(dateLayout, req.JoiningDate)
		if err != nil {
			return joiningDate, "joining_date must be YYYY-MM-DD"
		}
		// Offers are often accepted ahead of the start date, but not years ahead
		if parsed.Year() < 1950 || parsed.After(now.AddDate(1, 0, 0)) {
			return joiningDate, "joining_date must be within the next year"
		}
		joiningDate = pgtype.Date{Time: parsed, Valid: true}
	}
	return joiningDate, ""
}

// normalizeCreate validates an onboarding, defaulting the role to teacher and the
// joining date to today, and returns the joining date or the first problem found.
func normalizeCreate(req *CreateStaffRequest, now time.Time) (pgtype.Date, string) {
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	if req.Role == "" {
		req.Role = roleTeacher
	}

	joiningDate, msg := normalizeStaff(&req.StaffFields, now)
	switch {
	case msg != "":
		return joiningDate, msg
	case !validEmail(req.Email):
		return joiningDate, "a valid email is required"
	case !slices.Contains(staffRoles, req.Role):
		return joiningDate, "role must be teacher or staff"
	}
	if !joiningDate.Valid {
		joiningDate = pgtype.Date{Time: now, Valid: true}
	}
	return joiningDate, ""
}

// normalizeAssignment applies the default weekly periods and returns the first problem found.
func normalizeAssignment(req *AssignCourseRequest) string {
	if req.PeriodsPerWeek == 0 {
		req.PeriodsPerWeek = defaultPeriodsPerWeek
	}
	switch {
	case req.CourseID <= 0:
		return "course_id is required"
	case req.SectionID <= 0:
		return "section_id is required"
	case req.AcademicTermID != nil && *req.AcademicTermID <= 0:
		return "academic_term_id is invalid"
	case req.PeriodsPerWeek < 1 || req.PeriodsPerWeek > maxPeriodsPerWeek:
		return fmt.Sprintf("periods_per_week must be between 1 and %d", maxPeriodsPerWeek)
	}
	return ""
}

// normalizeCourse trims the course, applies defaults and returns the first problem found.
func normalizeCourse(req *CreateCourseRequest) string {
	req.Name = strings.TrimSpace(req.Name)
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Description = strings.TrimSpace(req.Description)
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Credits == nil {
		credits := 1.0
		req.Credits = &credits
	}

	switch {
	case req.Name == "" || len(req.Name) > 100:
		return "name is required and must be at most 100 characters"
	case req.Code == "" || len(req.Code) > 50:
		return "code is required and must be at most 50 characters"
	case req.DepartmentID != nil && *req.DepartmentID <= 0:
		return "department_id is invalid"
	case len(req.Description) > 1000:
		return "description must be at most 1000 characters"
	case *req.Credits < minCredits || *req.Credits > maxCredits:
		return fmt.Sprintf("credits must be between %.1f and %d", minCredits, maxCredits)
	case !slices.Contains(courseStatuses, req.Status):
		return "status must be active or archived"
	}
	return ""
}

func validEmail(email string) bool {
	if email == "" || len(email) > 255 {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}

// validPhone accepts common phone formatting with between 6 and 15 digits.
func validPhone(phone string) bool {
	if len(phone) > 50 {
		return false
	}
	digits := 0
	for i, c := range phone {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '+' && i == 0:
		case c == ' ' || c == '-' || c == '(' || c == ')' || c == '.':
		default:
			return false
		}
	}
	return digits >= 6 && digits <= 15
}

// today is the current calendar date in UTC, matching how dates are stored.
func today() time.Time {
	return time.Now().UTC().Truncate(24 * time.Hour)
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
		writeError(w, http.StatusNotFound, "staff member not found")
	case errors.Is(err, ErrAssignmentNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInvalidReference):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrEmployeeIDTaken), errors.Is(err, ErrAlreadyOnboarded), errors.Is(err, ErrEmailInUse),
		errors.Is(err, ErrCourseCodeTaken), errors.Is(err, ErrAlreadyAssigned), errors.Is(err, ErrSectionClosed),
		errors.Is(err, ErrCourseArchived), errors.Is(err, ErrStaffInactive):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, fallback)
	}
}
