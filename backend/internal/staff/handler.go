package staff

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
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
	// Keys of roles staff may be given; which roles exist is the institution's
	roleKeyPattern = regexp.MustCompile(`^[a-z0-9_]{1,50}$`)
	courseStatuses = []string{"active", "archived"}
)

// Handler exposes HTTP endpoints for the staff and course domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new staff HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// List handles GET /api/v1/staff?q=&department_id=&status=&employment_type=&page=&limit=
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	filter, msg := parseListFilter(r)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	staff, err := h.service.ListStaff(r.Context(), institutionID, filter)
	if err != nil {
		writeServiceError(w, r, err, "failed to list staff")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, staff)
}

// Stats handles GET /api/v1/staff/stats
func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	stats, err := h.service.Stats(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load staff statistics")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, stats)
}

// Get handles GET /api/v1/staff/{id}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	staffID, ok := httpx.PathID(w, r, "id", 64, "invalid staff id")
	if !ok {
		return
	}
	profile, err := h.service.GetProfile(r.Context(), institutionID, staffID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load staff member")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, profile)
}

// Create handles POST /api/v1/staff
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var req CreateStaffRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	joiningDate, msg := normalizeCreate(&req, today())
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	profile, err := h.service.CreateStaff(r.Context(), actor, req, joiningDate)
	if err != nil {
		writeServiceError(w, r, err, "failed to onboard staff member")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, profile)
}

// Update handles PUT /api/v1/staff/{id}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	staffID, ok := httpx.PathID(w, r, "id", 64, "invalid staff id")
	if !ok {
		return
	}
	var req UpdateStaffRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	joiningDate, msg := normalizeUpdate(&req, today())
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	profile, err := h.service.UpdateStaff(r.Context(), actor, staffID, req, joiningDate)
	if err != nil {
		writeServiceError(w, r, err, "failed to update staff member")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, profile)
}

// ListCourses handles GET /api/v1/staff/{id}/courses
func (h *Handler) ListCourses(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	staffID, ok := httpx.PathID(w, r, "id", 64, "invalid staff id")
	if !ok {
		return
	}
	courses, err := h.service.ListTeacherCourses(r.Context(), institutionID, staffID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list courses")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, courses)
}

// AssignCourse handles POST /api/v1/staff/{id}/courses
func (h *Handler) AssignCourse(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	staffID, ok := httpx.PathID(w, r, "id", 64, "invalid staff id")
	if !ok {
		return
	}
	var req AssignCourseRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeAssignment(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	assignment, err := h.service.AssignCourse(r.Context(), institutionID, staffID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to assign course")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, assignment)
}

// RemoveCourse handles DELETE /api/v1/staff/courses/{assignment_id}
func (h *Handler) RemoveCourse(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	assignmentID, ok := httpx.PathID(w, r, "assignment_id", 64, "invalid assignment id")
	if !ok {
		return
	}
	if err := h.service.RemoveCourseAssignment(r.Context(), institutionID, assignmentID); err != nil {
		writeServiceError(w, r, err, "failed to remove course assignment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListCatalog handles GET /api/v1/courses
func (h *Handler) ListCatalog(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	courses, err := h.service.ListCourses(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list courses")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, courses)
}

// CreateCatalogCourse handles POST /api/v1/courses
func (h *Handler) CreateCatalogCourse(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req CreateCourseRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeCourse(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	course, err := h.service.CreateCourse(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to create course")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, course)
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
		search := httpx.LikeEscaper.Replace(raw)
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
	case req.Phone != "" && !httpx.ValidPhone(req.Phone):
		return joiningDate, "phone must be a valid phone number"
	case req.EmergencyContact != "" && !httpx.ValidPhone(req.EmergencyContact):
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
	case !httpx.ValidEmail(req.Email):
		return joiningDate, "a valid email is required"
	}
	if msg := checkRoleKey(req.Role); msg != "" {
		return joiningDate, msg
	}
	if !joiningDate.Valid {
		joiningDate = pgtype.Date{Time: now, Valid: true}
	}
	return joiningDate, ""
}

// normalizeUpdate validates an update; an empty role keeps the account's.
func normalizeUpdate(req *UpdateStaffRequest, now time.Time) (pgtype.Date, string) {
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	joiningDate, msg := normalizeStaff(&req.StaffFields, now)
	if msg != "" {
		return joiningDate, msg
	}
	if req.Role != "" {
		if msg := checkRoleKey(req.Role); msg != "" {
			return joiningDate, msg
		}
	}
	return joiningDate, ""
}

// checkRoleKey refuses a malformed role key, or a learner role: students and
// guardians get theirs by enrollment, never by onboarding as staff. Whether
// the role exists, is active and may be handed out is the service's to check.
func checkRoleKey(role string) string {
	switch {
	case !roleKeyPattern.MatchString(role):
		return "role must be the key of one of your institution's roles"
	case slices.Contains(learnerRoles, role):
		return "students and guardians are enrolled, not onboarded as staff"
	}
	return ""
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

// today is the current calendar date in UTC, matching how dates are stored.
func today() time.Time {
	return time.Now().UTC().Truncate(24 * time.Hour)
}

// writeServiceError maps domain errors to responses; anything else stays internal.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "staff member not found")
	case errors.Is(err, ErrAssignmentNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInvalidReference):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrPrivilegedRole):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrEmployeeIDTaken), errors.Is(err, ErrAlreadyOnboarded), errors.Is(err, ErrEmailInUse),
		errors.Is(err, ErrCourseCodeTaken), errors.Is(err, ErrAlreadyAssigned), errors.Is(err, ErrSectionClosed),
		errors.Is(err, ErrCourseArchived), errors.Is(err, ErrStaffInactive), errors.Is(err, ErrLastRoleAdmin):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.ServerError(w, r, err, fallback)
	}
}
