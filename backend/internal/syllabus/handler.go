package syllabus

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// Input bounds, matching the columns they are stored in.
const (
	maxBodyBytes      = 64 << 10
	maxUnitTitleLen   = 150
	maxTopicTitleLen  = 200
	maxDescriptionLen = 2000
	maxRemarksLen     = 1000
	minPeriods        = 1
	maxPeriods        = 50
	// The most chapters or topics one reorder may name
	maxReorderIDs = 500
)

// Handler exposes HTTP endpoints for the syllabus domain.
type Handler struct {
	service *Service
}

// NewHandler creates a syllabus HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// GetLearnerSyllabus handles GET /api/v1/syllabus/learner?student_id=
func (h *Handler) GetLearnerSyllabus(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	studentID, ok := httpx.QueryID(w, r, "student_id")
	if !ok {
		return
	}
	resp, err := h.service.GetLearnerSyllabus(r.Context(), actor, studentID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the syllabus")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetCurriculum handles GET /api/v1/syllabus/curriculum?term_id=&grade_id=&course_id=
func (h *Handler) GetCurriculum(w http.ResponseWriter, r *http.Request) {
	actor, termID, gradeID, courseID, ok := scopeQuery(w, r)
	if !ok {
		return
	}
	resp, err := h.service.GetCurriculum(r.Context(), actor, termID, gradeID, courseID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the curriculum")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetOversight handles GET /api/v1/syllabus/oversight?term_id=&grade_id=&course_id=
func (h *Handler) GetOversight(w http.ResponseWriter, r *http.Request) {
	actor, termID, gradeID, courseID, ok := scopeQuery(w, r)
	if !ok {
		return
	}
	resp, err := h.service.GetOversight(r.Context(), actor, termID, gradeID, courseID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load syllabus oversight")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// CopyCurriculum handles POST /api/v1/syllabus/copy
func (h *Handler) CopyCurriculum(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req CopyCurriculumRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := validateCopy(req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.CopyCurriculum(r.Context(), actor, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to copy the curriculum")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// CreateUnit handles POST /api/v1/syllabus/units
func (h *Handler) CreateUnit(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req CreateUnitRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	msg := ""
	switch {
	case req.AcademicTermID <= 0:
		msg = "academic_term_id is required"
	case req.GradeID <= 0:
		msg = "grade_id is required"
	case req.CourseID <= 0:
		msg = "course_id is required"
	default:
		msg = normalizeUnit(&req.UnitDetails)
	}
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.CreateUnit(r.Context(), actor, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to create the chapter")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, resp)
}

// UpdateUnit handles PUT /api/v1/syllabus/units/{id}
func (h *Handler) UpdateUnit(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	id, ok := httpx.PathID(w, r, "id", 64, "invalid chapter id")
	if !ok {
		return
	}
	var req UnitDetails
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeUnit(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.UpdateUnit(r.Context(), actor, id, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to update the chapter")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// DeleteUnit handles DELETE /api/v1/syllabus/units/{id}
func (h *Handler) DeleteUnit(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	id, ok := httpx.PathID(w, r, "id", 64, "invalid chapter id")
	if !ok {
		return
	}
	resp, err := h.service.DeleteUnit(r.Context(), actor, id)
	if err != nil {
		writeServiceError(w, r, err, "failed to delete the chapter")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// ReorderUnits handles PUT /api/v1/syllabus/units/reorder
func (h *Handler) ReorderUnits(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req ReorderUnitsRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	msg := ""
	switch {
	case req.AcademicTermID <= 0:
		msg = "academic_term_id is required"
	case req.GradeID <= 0:
		msg = "grade_id is required"
	case req.CourseID <= 0:
		msg = "course_id is required"
	default:
		msg = validateIDs(req.UnitIDs, "unit_ids")
	}
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.ReorderUnits(r.Context(), actor, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to reorder the chapters")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// CreateTopic handles POST /api/v1/syllabus/topics
func (h *Handler) CreateTopic(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req CreateTopicRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if req.UnitID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "unit_id is required")
		return
	}
	in, msg := normalizeTopic(req.TopicDetails)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.CreateTopic(r.Context(), actor, req.UnitID, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to create the topic")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, resp)
}

// UpdateTopic handles PUT /api/v1/syllabus/topics/{id}
func (h *Handler) UpdateTopic(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	id, ok := httpx.PathID(w, r, "id", 64, "invalid topic id")
	if !ok {
		return
	}
	var req TopicDetails
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	in, msg := normalizeTopic(req)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.UpdateTopic(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to update the topic")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// DeleteTopic handles DELETE /api/v1/syllabus/topics/{id}
func (h *Handler) DeleteTopic(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	id, ok := httpx.PathID(w, r, "id", 64, "invalid topic id")
	if !ok {
		return
	}
	resp, err := h.service.DeleteTopic(r.Context(), actor, id)
	if err != nil {
		writeServiceError(w, r, err, "failed to delete the topic")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// ReorderTopics handles PUT /api/v1/syllabus/topics/reorder
func (h *Handler) ReorderTopics(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var req ReorderTopicsRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	msg := validateIDs(req.TopicIDs, "topic_ids")
	if req.UnitID <= 0 {
		msg = "unit_id is required"
	}
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	resp, err := h.service.ReorderTopics(r.Context(), actor, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to reorder the topics")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// ListTeachingClasses handles GET /api/v1/syllabus/teaching?term_id=
func (h *Handler) ListTeachingClasses(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	resp, err := h.service.ListTeachingClasses(r.Context(), actor, termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list your classes")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetSectionCourseSyllabus handles GET /api/v1/syllabus/sections/{section_id}/courses/{course_id}?term_id=
func (h *Handler) GetSectionCourseSyllabus(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	sectionID, ok := httpx.PathID(w, r, "section_id", 64, "invalid section id")
	if !ok {
		return
	}
	courseID, ok := httpx.PathID(w, r, "course_id", 32, "invalid course id")
	if !ok {
		return
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return
	}
	resp, err := h.service.GetSectionCourseSyllabus(r.Context(), actor, sectionID, int32(courseID), termID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the section's syllabus")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// SetTopicProgress handles PUT /api/v1/syllabus/sections/{section_id}/topics/{topic_id}/progress
func (h *Handler) SetTopicProgress(w http.ResponseWriter, r *http.Request) {
	actor, sectionID, req, ok := progressRequest(w, r)
	if !ok {
		return
	}
	topicID, ok := httpx.PathID(w, r, "topic_id", 64, "invalid topic id")
	if !ok {
		return
	}
	resp, err := h.service.SetTopicProgress(r.Context(), actor, sectionID, topicID, *req.IsCompleted, req.Remarks)
	if err != nil {
		writeServiceError(w, r, err, "failed to record progress")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// SetUnitProgress handles PUT /api/v1/syllabus/sections/{section_id}/units/{unit_id}/progress
func (h *Handler) SetUnitProgress(w http.ResponseWriter, r *http.Request) {
	actor, sectionID, req, ok := progressRequest(w, r)
	if !ok {
		return
	}
	if req.Remarks != nil {
		httpx.WriteError(w, http.StatusBadRequest, "remarks are recorded topic by topic, not for a whole chapter")
		return
	}
	unitID, ok := httpx.PathID(w, r, "unit_id", 64, "invalid chapter id")
	if !ok {
		return
	}
	resp, err := h.service.SetUnitProgress(r.Context(), actor, sectionID, unitID, *req.IsCompleted)
	if err != nil {
		writeServiceError(w, r, err, "failed to record progress")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// progressRequest reads the actor, the {section_id} parameter and a progress body.
func progressRequest(w http.ResponseWriter, r *http.Request) (Actor, int64, ProgressRequest, bool) {
	var req ProgressRequest
	actor, ok := actorFrom(w, r)
	if !ok {
		return actor, 0, req, false
	}
	sectionID, ok := httpx.PathID(w, r, "section_id", 64, "invalid section id")
	if !ok {
		return actor, 0, req, false
	}
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return actor, 0, req, false
	}
	if msg := normalizeProgress(&req); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return actor, 0, req, false
	}
	return actor, sectionID, req, true
}

// scopeQuery reads the actor and the optional term_id, grade_id and course_id parameters.
func scopeQuery(w http.ResponseWriter, r *http.Request) (Actor, *int32, *int32, *int32, bool) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return actor, nil, nil, nil, false
	}
	termID, ok := httpx.QueryID32(w, r, "term_id")
	if !ok {
		return actor, nil, nil, nil, false
	}
	gradeID, ok := httpx.QueryID32(w, r, "grade_id")
	if !ok {
		return actor, nil, nil, nil, false
	}
	courseID, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return actor, nil, nil, nil, false
	}
	return actor, termID, gradeID, courseID, true
}

// normalizeUnit trims a chapter's details and returns the first problem found.
func normalizeUnit(req *UnitDetails) string {
	req.Title = strings.TrimSpace(req.Title)
	req.Description = strings.TrimSpace(req.Description)
	switch {
	case req.Title == "":
		return "title is required"
	case utf8.RuneCountInString(req.Title) > maxUnitTitleLen:
		return fmt.Sprintf("title must be at most %d characters", maxUnitTitleLen)
	case utf8.RuneCountInString(req.Description) > maxDescriptionLen:
		return fmt.Sprintf("description must be at most %d characters", maxDescriptionLen)
	}
	return ""
}

// normalizeTopic trims, defaults and parses a topic's details, returning the
// first problem found.
func normalizeTopic(req TopicDetails) (TopicInput, string) {
	in := TopicInput{
		Title:            strings.TrimSpace(req.Title),
		Description:      strings.TrimSpace(req.Description),
		EstimatedPeriods: minPeriods,
	}
	switch {
	case in.Title == "":
		return in, "title is required"
	case utf8.RuneCountInString(in.Title) > maxTopicTitleLen:
		return in, fmt.Sprintf("title must be at most %d characters", maxTopicTitleLen)
	case utf8.RuneCountInString(in.Description) > maxDescriptionLen:
		return in, fmt.Sprintf("description must be at most %d characters", maxDescriptionLen)
	}
	if req.EstimatedPeriods != nil {
		if *req.EstimatedPeriods < minPeriods || *req.EstimatedPeriods > maxPeriods {
			return in, fmt.Sprintf("estimated_periods must be between %d and %d", minPeriods, maxPeriods)
		}
		in.EstimatedPeriods = *req.EstimatedPeriods
	}
	if req.TargetDate != nil {
		if raw := strings.TrimSpace(*req.TargetDate); raw != "" {
			d, err := time.Parse(dateLayout, raw)
			if err != nil {
				return in, "target_date must be YYYY-MM-DD"
			}
			in.TargetDate = pgtype.Date{Time: d, Valid: true}
		}
	}
	return in, ""
}

// normalizeProgress trims a progress note and returns the first problem found.
func normalizeProgress(req *ProgressRequest) string {
	if req.IsCompleted == nil {
		return "is_completed is required"
	}
	if req.Remarks != nil {
		trimmed := strings.TrimSpace(*req.Remarks)
		req.Remarks = &trimmed
		if utf8.RuneCountInString(trimmed) > maxRemarksLen {
			return fmt.Sprintf("remarks must be at most %d characters", maxRemarksLen)
		}
	}
	return ""
}

// validateIDs checks a reorder's ids: some, each positive and named once.
func validateIDs(ids []int64, field string) string {
	if len(ids) == 0 {
		return field + " must not be empty"
	}
	if len(ids) > maxReorderIDs {
		return fmt.Sprintf("%s may name at most %d items", field, maxReorderIDs)
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		switch {
		case id <= 0:
			return field + " must be positive ids"
		case seen[id]:
			return fmt.Sprintf("%s names %d more than once", field, id)
		}
		seen[id] = true
	}
	return ""
}

// validateCopy checks a copy request's references.
func validateCopy(req CopyCurriculumRequest) string {
	switch {
	case req.SourceTermID <= 0:
		return "source_term_id is required"
	case req.TargetTermID <= 0:
		return "target_term_id is required"
	case req.SourceTermID == req.TargetTermID:
		return "source and target terms must differ"
	case req.GradeID != nil && *req.GradeID <= 0:
		return "grade_id is invalid"
	case req.CourseID != nil && *req.CourseID <= 0:
		return "course_id is invalid"
	}
	return ""
}

func actorFrom(w http.ResponseWriter, r *http.Request) (Actor, bool) {
	actor, ok := httpx.ActorFrom(w, r)
	return Actor(actor), ok
}

// writeServiceError maps domain errors to responses; anything else stays internal.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	switch {
	case errors.Is(err, ErrTermNotFound), errors.Is(err, ErrUnitNotFound), errors.Is(err, ErrTopicNotFound),
		errors.Is(err, ErrSectionNotFound), errors.Is(err, ErrNoLearner):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrNotAssigned), errors.Is(err, ErrAdminOnly), errors.Is(err, ErrOversightOnly),
		errors.Is(err, ErrDeliveryOnly), errors.Is(err, ErrLearnerOnly):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrInvalidReference), errors.Is(err, ErrCurriculumMismatch):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSectionArchived), errors.Is(err, ErrTermArchived), errors.Is(err, ErrOrderChanged):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.ServerError(w, r, err, fallback)
	}
}
