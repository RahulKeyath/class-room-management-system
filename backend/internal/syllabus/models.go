package syllabus

import "time"

// Progress is how far a section has got through some part of its curriculum:
// a chapter, a course, or every course of a student's section. Topics are
// weighted by their estimated periods, so the completion percentage is
// completed_periods / total_periods; with every topic at the default single
// period that is simply the share of topics covered.
type Progress struct {
	TotalTopics          int     `json:"total_topics"`
	CompletedTopics      int     `json:"completed_topics"`
	TotalPeriods         int     `json:"total_periods"`
	CompletedPeriods     int     `json:"completed_periods"`
	CompletionPercentage float64 `json:"completion_percentage"`
}

// NewProgress is the progress of the given counts, with its percentage.
func NewProgress(totalTopics, completedTopics, totalPeriods, completedPeriods int) Progress {
	return Progress{
		TotalTopics:          totalTopics,
		CompletedTopics:      completedTopics,
		TotalPeriods:         totalPeriods,
		CompletedPeriods:     completedPeriods,
		CompletionPercentage: CompletionPercentage(completedPeriods, totalPeriods),
	}
}

// Plus is the progress of both parts together, its percentage taken from the
// summed periods (never an average of percentages).
func (p Progress) Plus(o Progress) Progress {
	return NewProgress(
		p.TotalTopics+o.TotalTopics, p.CompletedTopics+o.CompletedTopics,
		p.TotalPeriods+o.TotalPeriods, p.CompletedPeriods+o.CompletedPeriods,
	)
}

// Complete reports whether there is something to cover and all of it is.
func (p Progress) Complete() bool {
	return p.TotalTopics > 0 && p.CompletedTopics == p.TotalTopics
}

// CompletionPercentage is completed out of total as a percentage to one
// decimal place, rounding halves up, and 0 when there is nothing to complete.
// It is PostgreSQL's ROUND(completed * 100.0 / total, 1), computed in integers
// so every level of the syllabus rounds identically.
func CompletionPercentage(completed, total int) float64 {
	if total <= 0 || completed <= 0 {
		return 0
	}
	if completed >= total {
		return 100
	}
	tenths := (int64(completed)*2000 + int64(total)) / (2 * int64(total))
	return float64(tenths) / 10
}

// TermSummary is the term a syllabus belongs to. Archived terms are read-only.
type TermSummary struct {
	ID        int32  `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	IsCurrent bool   `json:"is_current"`
	StartDate string `json:"start_date"` // "YYYY-MM-DD"
	EndDate   string `json:"end_date"`   // "YYYY-MM-DD"
}

// GradeRef names a grade.
type GradeRef struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

// CourseRef names a course of the catalog.
type CourseRef struct {
	ID     int32  `json:"id"`
	Name   string `json:"name"`
	Code   string `json:"code"`
	Status string `json:"status"`
}

// SectionRef names a class section.
type SectionRef struct {
	ID          int64  `json:"id"`
	ClassName   string `json:"class_name"`
	SectionName string `json:"section_name"`
	GradeID     int32  `json:"grade_id"`
	GradeName   string `json:"grade_name"`
	Status      string `json:"status"`
}

// ── Blueprint (administrators and staff) ───────────────────────────

// BlueprintTopic is a topic of a chapter, with how many of the grade's
// sections have covered it.
type BlueprintTopic struct {
	ID                int64   `json:"id"`
	UnitID            int64   `json:"unit_id"`
	Title             string  `json:"title"`
	Description       string  `json:"description"`
	SortOrder         int32   `json:"sort_order"`
	EstimatedPeriods  int32   `json:"estimated_periods"`
	TargetDate        *string `json:"target_date"` // "YYYY-MM-DD"
	CompletedSections int32   `json:"completed_sections"`
}

// BlueprintUnit is a chapter of a course's curriculum with its topics in order.
type BlueprintUnit struct {
	ID           int64            `json:"id"`
	Title        string           `json:"title"`
	Description  string           `json:"description"`
	SortOrder    int32            `json:"sort_order"`
	TopicCount   int              `json:"topic_count"`
	TotalPeriods int              `json:"total_periods"`
	Topics       []BlueprintTopic `json:"topics"`
}

// CoverageItem is a (grade, course) of a term that has a blueprint.
type CoverageItem struct {
	GradeID      int32  `json:"grade_id"`
	GradeName    string `json:"grade_name"`
	CourseID     int32  `json:"course_id"`
	CourseName   string `json:"course_name"`
	CourseCode   string `json:"course_code"`
	UnitCount    int32  `json:"unit_count"`
	TopicCount   int32  `json:"topic_count"`
	TotalPeriods int32  `json:"total_periods"`
}

// CurriculumResponse is a course's blueprint for a grade in a term, when both
// are chosen, and which of the term's grades and courses have one.
type CurriculumResponse struct {
	Term         TermSummary     `json:"term"`
	Grade        *GradeRef       `json:"grade"`
	Course       *CourseRef      `json:"course"`
	Units        []BlueprintUnit `json:"units"`
	TopicCount   int             `json:"topic_count"`
	TotalPeriods int             `json:"total_periods"`
	// The grade's active sections in the term, all of which share the blueprint
	SectionCount int32          `json:"section_count"`
	Coverage     []CoverageItem `json:"coverage"`
}

// ── Delivery ───────────────────────────────────────────────────────

// SectionCourseProgress is how far one section has got through one course.
type SectionCourseProgress struct {
	SectionID       int64      `json:"section_id"`
	ClassName       string     `json:"class_name"`
	SectionName     string     `json:"section_name"`
	SectionStatus   string     `json:"section_status"`
	GradeID         int32      `json:"grade_id"`
	GradeName       string     `json:"grade_name"`
	CourseID        int32      `json:"course_id"`
	CourseName      string     `json:"course_name"`
	CourseCode      string     `json:"course_code"`
	TeacherNames    []string   `json:"teacher_names"`
	PeriodsPerWeek  int32      `json:"periods_per_week"`
	TotalUnits      int32      `json:"total_units"`
	CompletedUnits  int32      `json:"completed_units"` // chapters with every topic covered
	Progress        Progress   `json:"progress"`
	LastCompletedAt *time.Time `json:"last_completed_at"`
}

// OversightSummary sums up the pairs of an oversight view.
type OversightSummary struct {
	Pairs        int `json:"pairs"`
	NoCurriculum int `json:"no_curriculum"` // the grade has no blueprint for the course
	NotStarted   int `json:"not_started"`
	Completed    int `json:"completed"`
	// Period-weighted across every pair with a blueprint
	Progress Progress `json:"progress"`
}

// OversightResponse compares how far each section has got in each course.
type OversightResponse struct {
	Term    TermSummary             `json:"term"`
	Summary OversightSummary        `json:"summary"`
	Items   []SectionCourseProgress `json:"items"`
}

// TeachingResponse lists the classes a teacher teaches in a term (every class,
// for an administrator) with how far each has got.
type TeachingResponse struct {
	Term    TermSummary             `json:"term"`
	Classes []SectionCourseProgress `json:"classes"`
}

// TopicProgress is a topic of the blueprint with a section's progress on it.
type TopicProgress struct {
	ID               int64      `json:"id"`
	UnitID           int64      `json:"unit_id"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	SortOrder        int32      `json:"sort_order"`
	EstimatedPeriods int32      `json:"estimated_periods"`
	TargetDate       *string    `json:"target_date"` // "YYYY-MM-DD"
	IsCompleted      bool       `json:"is_completed"`
	CompletedAt      *time.Time `json:"completed_at"`
	CompletedByName  *string    `json:"completed_by_name"`
	Remarks          string     `json:"remarks"`
	UpdatedAt        *time.Time `json:"updated_at"` // the section's last change to it
}

// UnitProgress is a chapter with a section's progress through it.
type UnitProgress struct {
	ID          int64           `json:"id"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	SortOrder   int32           `json:"sort_order"`
	Progress    Progress        `json:"progress"`
	Topics      []TopicProgress `json:"topics"`
}

// SectionSyllabusResponse is one section's checklist for one course.
type SectionSyllabusResponse struct {
	Term           TermSummary    `json:"term"`
	Section        SectionRef     `json:"section"`
	Course         CourseRef      `json:"course"`
	TeacherNames   []string       `json:"teacher_names"`
	PeriodsPerWeek int32          `json:"periods_per_week"`
	Progress       Progress       `json:"progress"`
	Units          []UnitProgress `json:"units"`
	// Whether the caller may mark topics: an administrator, or a teacher of the
	// course in the section, while the section is active and the term open
	CanEdit bool `json:"can_edit"`
}

// ── Students and parents ───────────────────────────────────────────

// WardItem is one of a parent's children.
type WardItem struct {
	StudentID int64   `json:"student_id"`
	FullName  string  `json:"full_name"`
	ClassName *string `json:"class_name"`
}

// LearnerRef is the student a learner view is for.
type LearnerRef struct {
	ID              int64  `json:"id"`
	FullName        string `json:"full_name"`
	AdmissionNumber string `json:"admission_number"`
	ClassName       string `json:"class_name"`
}

// LearnerSubject is a course of the student's section with its chapters.
type LearnerSubject struct {
	CourseID       int32          `json:"course_id"`
	CourseName     string         `json:"course_name"`
	CourseCode     string         `json:"course_code"`
	TeacherNames   []string       `json:"teacher_names"`
	PeriodsPerWeek int32          `json:"periods_per_week"`
	Progress       Progress       `json:"progress"`
	Units          []UnitProgress `json:"units"`
}

// LearnerSummary sums up a student's section across its subjects.
type LearnerSummary struct {
	// Period-weighted across every subject
	Progress       Progress `json:"progress"`
	TotalUnits     int      `json:"total_units"`
	CompletedUnits int      `json:"completed_units"`
	ActiveSubjects int      `json:"active_subjects"`
}

// LearnerSyllabusResponse is a student's syllabus: their section's progress
// through every subject it takes. Term and section are null for a student who
// is not placed in a section.
type LearnerSyllabusResponse struct {
	Student  LearnerRef       `json:"student"`
	Wards    []WardItem       `json:"wards,omitempty"` // parents only
	Term     *TermSummary     `json:"term"`
	Section  *SectionRef      `json:"section"`
	Summary  LearnerSummary   `json:"summary"`
	Subjects []LearnerSubject `json:"subjects"`
}

// ── Requests ───────────────────────────────────────────────────────

// UnitDetails are what can change about a chapter; it is also the body that changes them.
type UnitDetails struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// CreateUnitRequest adds a chapter, last, to a course's blueprint for a grade in a term.
type CreateUnitRequest struct {
	AcademicTermID int32 `json:"academic_term_id"`
	GradeID        int32 `json:"grade_id"`
	CourseID       int32 `json:"course_id"`
	UnitDetails
}

// ReorderUnitsRequest puts every chapter of a course's blueprint in a new order.
type ReorderUnitsRequest struct {
	AcademicTermID int32   `json:"academic_term_id"`
	GradeID        int32   `json:"grade_id"`
	CourseID       int32   `json:"course_id"`
	UnitIDs        []int64 `json:"unit_ids"`
}

// TopicDetails are what can change about a topic; it is also the body that changes them.
type TopicDetails struct {
	Title            string  `json:"title"`
	Description      string  `json:"description"`
	EstimatedPeriods *int32  `json:"estimated_periods"` // null = 1
	TargetDate       *string `json:"target_date"`       // "YYYY-MM-DD"; null or "" for none
}

// CreateTopicRequest adds a topic, last, to a chapter.
type CreateTopicRequest struct {
	UnitID int64 `json:"unit_id"`
	TopicDetails
}

// ReorderTopicsRequest puts every topic of a chapter in a new order.
type ReorderTopicsRequest struct {
	UnitID   int64   `json:"unit_id"`
	TopicIDs []int64 `json:"topic_ids"`
}

// CopyCurriculumRequest copies one term's blueprints into another, optionally
// only those of one grade and/or course.
type CopyCurriculumRequest struct {
	SourceTermID int32  `json:"source_term_id"`
	TargetTermID int32  `json:"target_term_id"`
	GradeID      *int32 `json:"grade_id"`
	CourseID     *int32 `json:"course_id"`
}

// CopyScope is a (grade, course) blueprint a copy took or left alone.
type CopyScope struct {
	GradeID    int32  `json:"grade_id"`
	GradeName  string `json:"grade_name"`
	CourseID   int32  `json:"course_id"`
	CourseName string `json:"course_name"`
	CourseCode string `json:"course_code"`
}

// CopyCurriculumResponse says what a copy did. Blueprints the target term
// already had chapters for are skipped, never merged or overwritten.
type CopyCurriculumResponse struct {
	CopiedUnits    int64       `json:"copied_units"`
	CopiedTopics   int64       `json:"copied_topics"`
	CopiedCourses  []CopyScope `json:"copied_courses"`
	SkippedCourses []CopyScope `json:"skipped_courses"`
}

// ProgressRequest marks a topic, or every topic of a chapter, covered or not.
type ProgressRequest struct {
	IsCompleted *bool `json:"is_completed"`
	// A teaching note; null leaves the current one. Chapter-wide marks take none.
	Remarks *string `json:"remarks"`
}
