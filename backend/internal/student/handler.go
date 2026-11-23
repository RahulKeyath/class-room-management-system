package student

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
	maxBodyBytes = 16 << 10
	defaultLimit = 20
	maxLimit     = 100
)

var (
	enrollmentStatuses = []string{"active", "inactive", "graduated", "transferred"}
	genders            = []string{"male", "female", "other", "unspecified"}
	bloodGroups        = []string{"", "A+", "A-", "B+", "B-", "AB+", "AB-", "O+", "O-"}
	relationships      = []string{"father", "mother", "guardian", "grandparent", "sibling", "other"}

	likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
)

// Handler exposes HTTP endpoints for the student domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new student HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// RequireRole restricts a route to the given role slugs.
func RequireRole(slugs ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if slug, _ := auth.RoleSlugFromContext(r.Context()); !slices.Contains(slugs, slug) {
				writeError(w, http.StatusForbidden, "you do not have access to student records")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// List handles GET /api/v1/students?q=&grade_id=&section_id=&status=&page=&limit=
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
	students, err := h.service.ListStudents(r.Context(), institutionID, filter)
	if err != nil {
		writeServiceError(w, err, "failed to list students")
		return
	}
	writeJSON(w, http.StatusOK, students)
}

// Stats handles GET /api/v1/students/stats
func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	stats, err := h.service.Stats(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, err, "failed to load student statistics")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// Get handles GET /api/v1/students/{id}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	studentID, ok := pathID(w, r)
	if !ok {
		return
	}
	profile, err := h.service.GetProfile(r.Context(), institutionID, studentID)
	if err != nil {
		writeServiceError(w, err, "failed to load student")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

// Enroll handles POST /api/v1/students/enroll
func (h *Handler) Enroll(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	var req EnrollStudentRequest
	if !decodeBody(w, r, &req) {
		return
	}
	dob, enrolledAt, msg := normalizeEnrollment(&req, today())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	profile, err := h.service.EnrollStudent(r.Context(), institutionID, req, dob, enrolledAt)
	if err != nil {
		writeServiceError(w, err, "failed to enrol student")
		return
	}
	writeJSON(w, http.StatusCreated, profile)
}

// Update handles PUT /api/v1/students/{id}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	studentID, ok := pathID(w, r)
	if !ok {
		return
	}
	var req UpdateStudentRequest
	if !decodeBody(w, r, &req) {
		return
	}
	dob, msg := normalizeStudent(&req, today())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	profile, err := h.service.UpdateStudent(r.Context(), institutionID, studentID, req, dob)
	if err != nil {
		writeServiceError(w, err, "failed to update student")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

// LinkGuardian handles POST /api/v1/students/{id}/guardians
func (h *Handler) LinkGuardian(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := institutionIDFrom(w, r)
	if !ok {
		return
	}
	studentID, ok := pathID(w, r)
	if !ok {
		return
	}
	var req LinkGuardianRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if msg := normalizeLink(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	profile, err := h.service.LinkGuardian(r.Context(), institutionID, studentID, req)
	if err != nil {
		writeServiceError(w, err, "failed to link guardian")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

// parseListFilter reads the directory filters and pagination from the query string.
func parseListFilter(r *http.Request) (ListFilter, string) {
	query := r.URL.Query()
	filter := ListFilter{Page: 1, Limit: defaultLimit}

	if raw := query.Get("grade_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || id <= 0 {
			return filter, "invalid grade_id parameter"
		}
		gradeID := int32(id)
		filter.GradeID = &gradeID
	}
	if raw := query.Get("section_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return filter, "invalid section_id parameter"
		}
		filter.SectionID = &id
	}
	if raw := strings.ToLower(strings.TrimSpace(query.Get("status"))); raw != "" && raw != "all" {
		if !slices.Contains(enrollmentStatuses, raw) {
			return filter, "invalid status parameter"
		}
		filter.Status = &raw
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

// normalizeStudent trims the student details, applies defaults and returns the
// parsed date of birth or the first problem found.
func normalizeStudent(req *StudentFields, now time.Time) (dob pgtype.Date, msg string) {
	req.FullName = strings.TrimSpace(req.FullName)
	req.AdmissionNumber = strings.ToUpper(strings.TrimSpace(req.AdmissionNumber))
	req.RollNumber = strings.TrimSpace(req.RollNumber)
	req.DateOfBirth = strings.TrimSpace(req.DateOfBirth)
	req.Gender = strings.ToLower(strings.TrimSpace(req.Gender))
	req.BloodGroup = strings.ToUpper(strings.TrimSpace(req.BloodGroup))
	req.EmergencyContact = strings.TrimSpace(req.EmergencyContact)
	req.Address = strings.TrimSpace(req.Address)
	req.EnrollmentStatus = strings.ToLower(strings.TrimSpace(req.EnrollmentStatus))
	if req.Gender == "" {
		req.Gender = "unspecified"
	}
	if req.EnrollmentStatus == "" {
		req.EnrollmentStatus = "active"
	}

	switch {
	case req.FullName == "" || len(req.FullName) > 150:
		return dob, "full_name is required and must be at most 150 characters"
	case req.AdmissionNumber == "" || len(req.AdmissionNumber) > 50:
		return dob, "admission_number is required and must be at most 50 characters"
	case len(req.RollNumber) > 50:
		return dob, "roll_number must be at most 50 characters"
	case req.GradeID != nil && *req.GradeID <= 0:
		return dob, "grade_id is invalid"
	case req.SectionID != nil && *req.SectionID <= 0:
		return dob, "section_id is invalid"
	case !slices.Contains(genders, req.Gender):
		return dob, "gender must be one of male, female, other or unspecified"
	case !slices.Contains(bloodGroups, req.BloodGroup):
		return dob, "blood_group is invalid"
	case req.EmergencyContact != "" && !validPhone(req.EmergencyContact):
		return dob, "emergency_contact must be a valid phone number"
	case len(req.Address) > 500:
		return dob, "address must be at most 500 characters"
	case !slices.Contains(enrollmentStatuses, req.EnrollmentStatus):
		return dob, "enrollment_status is invalid"
	}

	if req.DateOfBirth != "" {
		parsed, err := time.Parse(dateLayout, req.DateOfBirth)
		if err != nil {
			return dob, "date_of_birth must be YYYY-MM-DD"
		}
		if !parsed.Before(now) || parsed.Year() < 1900 {
			return dob, "date_of_birth must be in the past"
		}
		dob = pgtype.Date{Time: parsed, Valid: true}
	}
	return dob, ""
}

// normalizeEnrollment validates an enrolment, defaulting the emergency contact
// to the guardian's phone, and returns the parsed dates or the first problem found.
func normalizeEnrollment(req *EnrollStudentRequest, now time.Time) (dob, enrolledAt pgtype.Date, msg string) {
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.EnrolledAt = strings.TrimSpace(req.EnrolledAt)
	if req.Guardian != nil {
		if msg := normalizeGuardian(req.Guardian); msg != "" {
			return dob, enrolledAt, "guardian: " + msg
		}
		if strings.TrimSpace(req.EmergencyContact) == "" {
			req.EmergencyContact = req.Guardian.Phone
		}
	}

	dob, msg = normalizeStudent(&req.StudentFields, now)
	switch {
	case msg != "":
		return dob, enrolledAt, msg
	case !validEmail(req.Email):
		return dob, enrolledAt, "a valid email is required"
	case req.Guardian != nil && req.Guardian.Email == req.Email:
		return dob, enrolledAt, "the guardian's email must differ from the student's"
	}

	enrolled := now
	if req.EnrolledAt != "" {
		parsed, err := time.Parse(dateLayout, req.EnrolledAt)
		if err != nil {
			return dob, enrolledAt, "enrolled_at must be YYYY-MM-DD"
		}
		enrolled = parsed
	}
	return dob, pgtype.Date{Time: enrolled, Valid: true}, ""
}

// normalizeGuardian trims the guardian, applies defaults and returns the first problem found.
func normalizeGuardian(g *GuardianInput) string {
	g.FullName = strings.TrimSpace(g.FullName)
	g.Email = strings.ToLower(strings.TrimSpace(g.Email))
	g.Phone = strings.TrimSpace(g.Phone)
	g.AlternatePhone = strings.TrimSpace(g.AlternatePhone)
	g.Relationship = strings.ToLower(strings.TrimSpace(g.Relationship))
	g.Occupation = strings.TrimSpace(g.Occupation)
	g.Address = strings.TrimSpace(g.Address)
	if g.Relationship == "" {
		g.Relationship = "guardian"
	}

	switch {
	case g.FullName == "" || len(g.FullName) > 150:
		return "full_name is required and must be at most 150 characters"
	case !validEmail(g.Email):
		return "a valid email is required"
	case !validPhone(g.Phone):
		return "a valid phone number is required"
	case g.AlternatePhone != "" && !validPhone(g.AlternatePhone):
		return "alternate_phone must be a valid phone number"
	case !slices.Contains(relationships, g.Relationship):
		return "relationship must be one of " + strings.Join(relationships, ", ")
	case len(g.Occupation) > 100:
		return "occupation must be at most 100 characters"
	case len(g.Address) > 500:
		return "address must be at most 500 characters"
	}
	return ""
}

// normalizeLink checks that exactly one way of identifying the guardian is given.
func normalizeLink(req *LinkGuardianRequest) string {
	switch {
	case (req.GuardianID == nil) == (req.Guardian == nil):
		return "provide either guardian_id or guardian"
	case req.GuardianID != nil && *req.GuardianID <= 0:
		return "guardian_id is invalid"
	case req.Guardian != nil:
		if msg := normalizeGuardian(req.Guardian); msg != "" {
			return "guardian: " + msg
		}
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

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid student id")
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
		writeError(w, http.StatusNotFound, "student not found")
	case errors.Is(err, ErrInvalidReference):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrAdmissionTaken), errors.Is(err, ErrAlreadyEnrolled), errors.Is(err, ErrEmailInUse),
		errors.Is(err, ErrSectionFull), errors.Is(err, ErrSectionClosed):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, fallback)
	}
}
