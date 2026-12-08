package gradebook

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// nowFunc is the clock demo assessments are dated against, and that says which
// assessments are upcoming and which results are new; tests replace it.
var nowFunc = time.Now

const (
	maxBodyBytes  = 256 << 10
	maxBatchSize  = 500
	maxTitleLen   = 150
	maxRemarksLen = 255
	// NUMERIC(5,2) holds at most 999.99
	maxMarks = 999.99
)

// Handler exposes HTTP endpoints for the gradebook domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new gradebook HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// ListClasses handles GET /api/v1/gradebook/classes?term_id=
func (h *Handler) ListClasses(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	resp, err := h.service.ListClasses(r.Context(), actor, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list classes")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// ListAssessments handles GET /api/v1/gradebook/assessments?term_id=&section_id=&course_id=
func (h *Handler) ListAssessments(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	sectionID, ok := httpx.QueryID(w, r, "section_id")
	if !ok {
		return
	}
	courseID, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return
	}
	resp, err := h.service.ListAssessments(r.Context(), actor, termID, sectionID, courseID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list assessments")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// CreateAssessment handles POST /api/v1/gradebook/assessments
func (h *Handler) CreateAssessment(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req CreateAssessmentRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	date, msg := normalizeAssessment(&req)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.CreateAssessment(r.Context(), actor, req, date)
	if err != nil {
		writeServiceError(w, r, err, "failed to create assessment")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, resp)
}

// UpdateAssessment handles PUT /api/v1/gradebook/assessments/{id}
func (h *Handler) UpdateAssessment(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assessmentID(w, r)
	if !ok {
		return
	}
	var req AssessmentDetails
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	date, msg := normalizeDetails(&req)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.UpdateAssessment(r.Context(), actor, id, req, date)
	if err != nil {
		writeServiceError(w, r, err, "failed to update assessment")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// UpdateAssessmentStatus handles PATCH /api/v1/gradebook/assessments/{id}/status.
// Completing an assessment publishes its results, once every student has one.
func (h *Handler) UpdateAssessmentStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assessmentID(w, r)
	if !ok {
		return
	}
	var req AssessmentStatusRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if !ValidStatus(req.Status) {
		httpx.WriteError(w, http.StatusBadRequest, "status must be draft, published or completed")
		return
	}
	resp, err := h.service.UpdateAssessmentStatus(r.Context(), actor, id, req.Status)
	if err != nil {
		writeServiceError(w, r, err, "failed to update assessment status")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// DeleteAssessment handles DELETE /api/v1/gradebook/assessments/{id}
func (h *Handler) DeleteAssessment(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assessmentID(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteAssessment(r.Context(), actor, id); err != nil {
		writeServiceError(w, r, err, "failed to delete assessment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetGradebookRoster handles GET /api/v1/gradebook/assessments/{id}/roster
func (h *Handler) GetGradebookRoster(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assessmentID(w, r)
	if !ok {
		return
	}
	resp, err := h.service.GetRoster(r.Context(), actor, id)
	if err != nil {
		writeServiceError(w, r, err, "failed to load gradebook")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// SaveMarks handles POST /api/v1/gradebook/assessments/marks
func (h *Handler) SaveMarks(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req SaveMarksRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeMarks(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.SaveMarks(r.Context(), actor, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to save marks")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetReportCard handles GET /api/v1/gradebook/report-card?student_id=&term_id=&scope=
func (h *Handler) GetReportCard(w http.ResponseWriter, r *http.Request) {
	actor, scope, studentID, termID, ok := studentQuery(w, r)
	if !ok {
		return
	}
	resp, err := h.service.GetReportCardScoped(r.Context(), actor, scope, studentID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load report card")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetPerformance handles GET /api/v1/gradebook/performance?student_id=&term_id=&scope=
func (h *Handler) GetPerformance(w http.ResponseWriter, r *http.Request) {
	actor, scope, studentID, termID, ok := studentQuery(w, r)
	if !ok {
		return
	}
	resp, err := h.service.GetPerformanceAnalyticsScoped(r.Context(), actor, scope, studentID, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load performance analytics")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetStudentTestFeed handles GET /api/v1/gradebook/test-feed?student_id=&term_id=&course_id=&status=&scope=
func (h *Handler) GetStudentTestFeed(w http.ResponseWriter, r *http.Request) {
	actor, scope, studentID, termID, ok := studentQuery(w, r)
	if !ok {
		return
	}
	courseID, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return
	}
	filter := strings.TrimSpace(r.URL.Query().Get("status"))
	if filter != "" && !ValidFeedFilter(filter) {
		httpx.WriteError(w, http.StatusBadRequest, "status must be graded, pending, absent, excused, upcoming or recent")
		return
	}
	resp, err := h.service.GetStudentTestFeedScoped(r.Context(), actor, scope, studentID, termID, courseID, filter)
	if err != nil {
		writeServiceError(w, r, err, "failed to load test feed")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetInstitutionalReportCard handles GET /api/v1/gradebook/institutional-overview?term_id=
func (h *Handler) GetInstitutionalReportCard(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	resp, err := h.service.GetInstitutionalReportCard(r.Context(), actor, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the school report")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetInstitutionalAnalytics handles GET /api/v1/gradebook/institutional-analytics?term_id=&grade_id=
func (h *Handler) GetInstitutionalAnalytics(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	gradeID, ok := httpx.QueryID32(w, r, "grade_id")
	if !ok {
		return
	}
	resp, err := h.service.GetInstitutionalAnalytics(r.Context(), actor, termID, gradeID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load school analytics")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// normalizeAssessment trims and defaults a new assessment, parses its date and
// returns the first problem found.
func normalizeAssessment(req *CreateAssessmentRequest) (time.Time, string) {
	switch {
	case req.AcademicTermID <= 0:
		return time.Time{}, "academic_term_id is required"
	case req.GradeID <= 0:
		return time.Time{}, "grade_id is required"
	case req.SectionID != nil && *req.SectionID <= 0:
		return time.Time{}, "section_id is invalid"
	case req.CourseID <= 0:
		return time.Time{}, "course_id is required"
	}
	return normalizeDetails(&req.AssessmentDetails)
}

// normalizeDetails trims and defaults an assessment's details, new or changed,
// parses its date and returns the first problem found.
func normalizeDetails(req *AssessmentDetails) (time.Time, string) {
	req.Title = strings.TrimSpace(req.Title)
	if req.AssessmentType == "" {
		req.AssessmentType = TypeExam
	}
	if req.WeightPercentage == 0 {
		req.WeightPercentage = 100
	}
	req.TotalMarks = round(req.TotalMarks, 2)
	req.PassingMarks = round(req.PassingMarks, 2)
	req.WeightPercentage = round(req.WeightPercentage, 2)
	switch {
	case req.Title == "":
		return time.Time{}, "title is required"
	case utf8.RuneCountInString(req.Title) > maxTitleLen:
		return time.Time{}, fmt.Sprintf("title must be at most %d characters", maxTitleLen)
	case !req.AssessmentType.Valid():
		return time.Time{}, "assessment_type must be exam, midterm, final, quiz, assignment or project"
	case !(req.TotalMarks > 0 && req.TotalMarks <= maxMarks):
		return time.Time{}, fmt.Sprintf("total_marks must be greater than 0 and at most %g", maxMarks)
	case !(req.PassingMarks >= 0 && req.PassingMarks <= req.TotalMarks):
		return time.Time{}, "passing_marks must be between 0 and total_marks"
	case !(req.WeightPercentage > 0 && req.WeightPercentage <= 100):
		return time.Time{}, "weight_percentage must be greater than 0 and at most 100"
	}
	date, err := time.Parse(dateLayout, strings.TrimSpace(req.AssessmentDate))
	if err != nil {
		return time.Time{}, "assessment_date must be YYYY-MM-DD"
	}
	return date, ""
}

// normalizeMarks trims remarks, rounds marks to the column's two decimals and
// returns the first problem found. Marks over the total are caught by the
// service, which knows the total.
func normalizeMarks(req *SaveMarksRequest) string {
	switch {
	case req.AssessmentID <= 0:
		return "assessment_id is required"
	case len(req.Marks) == 0:
		return "marks must not be empty"
	case len(req.Marks) > maxBatchSize:
		return fmt.Sprintf("at most %d results can be saved at once", maxBatchSize)
	}
	seen := make(map[int64]bool, len(req.Marks))
	for i := range req.Marks {
		m := &req.Marks[i]
		m.Remarks = strings.TrimSpace(m.Remarks)
		if m.MarksObtained != nil {
			v := round(*m.MarksObtained, 2)
			m.MarksObtained = &v
		}
		switch {
		case m.StudentID <= 0:
			return "every result needs a student_id"
		case seen[m.StudentID]:
			return fmt.Sprintf("student %d appears more than once", m.StudentID)
		case m.IsAbsent && m.MarksObtained != nil:
			return fmt.Sprintf("student %d is marked absent, so cannot have marks", m.StudentID)
		case m.IsExcused && !m.IsAbsent:
			return fmt.Sprintf("student %d is excused, so must be marked absent", m.StudentID)
		case m.MarksObtained != nil && *m.MarksObtained < 0:
			return fmt.Sprintf("marks for student %d must not be negative", m.StudentID)
		case utf8.RuneCountInString(m.Remarks) > maxRemarksLen:
			return fmt.Sprintf("remarks must be at most %d characters", maxRemarksLen)
		}
		seen[m.StudentID] = true
	}
	return ""
}

// studentQuery reads the actor and the optional student_id, term_id and
// scope parameters. scope=self asks for the account's own results (or its
// ward's) even when it also grades; it is the only scope there is.
func studentQuery(w http.ResponseWriter, r *http.Request) (Actor, Scope, *int64, *int32, bool) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return Actor{}, AnyStudent, nil, nil, false
	}
	scope := AnyStudent
	switch strings.TrimSpace(r.URL.Query().Get("scope")) {
	case "":
	case "self":
		scope = OwnStudent
	default:
		httpx.WriteError(w, http.StatusBadRequest, "scope must be self")
		return Actor{}, AnyStudent, nil, nil, false
	}
	studentID, ok := httpx.QueryID(w, r, "student_id")
	if !ok {
		return Actor{}, AnyStudent, nil, nil, false
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return Actor{}, AnyStudent, nil, nil, false
	}
	return actor, scope, studentID, termID, true
}

// assessmentID reads the {id} path parameter.
func assessmentID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return httpx.PathID(w, r, "id", 64, "invalid assessment id")
}

func actorFrom(w http.ResponseWriter, r *http.Request) (Actor, bool) {
	return httpx.ActorFrom(w, r)
}

// writeServiceError maps domain errors to responses; anything else stays internal.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	switch {
	case errors.Is(err, ErrAssessmentNotFound), errors.Is(err, ErrTermNotFound), errors.Is(err, ErrStudentNotFound),
		errors.Is(err, ErrNoReportCard):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrNotAssigned), errors.Is(err, ErrNotYourStudent), errors.Is(err, ErrGradeWideNotAllowed),
		errors.Is(err, ErrClassTeacherOnly), errors.Is(err, ErrAdminOnly), errors.Is(err, ErrSelfNotGranted):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrStudentNotOnRoster), errors.Is(err, ErrMarksOutOfRange), errors.Is(err, ErrDateOutsideTerm),
		errors.Is(err, ErrInvalidReference):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSectionClosed), errors.Is(err, ErrAssessmentHasResults), errors.Is(err, ErrResultsIncomplete):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.ServerError(w, r, err, fallback)
	}
}
