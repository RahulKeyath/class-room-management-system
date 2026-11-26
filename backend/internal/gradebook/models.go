package gradebook

import "fmt"

// AssessmentType is the kind of an assessment.
type AssessmentType string

const (
	TypeExam       AssessmentType = "exam"
	TypeMidterm    AssessmentType = "midterm"
	TypeFinal      AssessmentType = "final"
	TypeQuiz       AssessmentType = "quiz"
	TypeAssignment AssessmentType = "assignment"
	TypeProject    AssessmentType = "project"
)

// Valid reports whether t is one of the assessment types.
func (t AssessmentType) Valid() bool {
	switch t {
	case TypeExam, TypeMidterm, TypeFinal, TypeQuiz, TypeAssignment, TypeProject:
		return true
	}
	return false
}

// The grades recorded for a student absent from an assessment: an absence
// counts as zero, an excused one is left out of their standing.
const (
	GradeAbsent  = "AB"
	GradeExcused = "EX"
)

// DeriveGrade is the letter grade for marks out of total:
// 90%+ A+, 80-89% A, 70-79% B+, 60-69% B, 50-59% C, below 50% F.
func DeriveGrade(marks, total float64) string {
	if total <= 0 {
		return "F"
	}
	pct := (marks / total) * 100.0
	switch {
	case pct >= 90:
		return "A+"
	case pct >= 80:
		return "A"
	case pct >= 70:
		return "B+"
	case pct >= 60:
		return "B"
	case pct >= 50:
		return "C"
	default:
		return "F"
	}
}

// GradePoint is a letter grade on the 4.0 scale.
func GradePoint(grade string) float64 {
	switch grade {
	case "A+":
		return 4.0
	case "A":
		return 3.7
	case "B+":
		return 3.3
	case "B":
		return 3.0
	case "C":
		return 2.0
	default:
		return 0
	}
}

// LearningStyle names the strength that doing well in a kind of assessment shows.
func (t AssessmentType) LearningStyle() string {
	switch t {
	case TypeProject:
		return "Continuous Builder"
	case TypeAssignment:
		return "Steady Practitioner"
	case TypeQuiz:
		return "Recall Sprinter"
	case TypeMidterm:
		return "Checkpoint Consolidator"
	case TypeFinal:
		return "Cumulative Synthesizer"
	default:
		return "Timed Problem Solver"
	}
}

// Mastery bands, from the lowest. A percentage is measured against fixed bands,
// never against classmates.
const (
	BandFoundational = "Foundational" // below 60%
	BandDeveloping   = "Developing"   // 60-69%
	BandProficient   = "Proficient"   // 70-79%
	BandAdvanced     = "Advanced"     // 80-89%
	BandMastery      = "Mastery"      // 90%+
	BandPeak         = "Peak Mastery" // what Mastery aims at
)

// MasteryBand is the mastery band of a percentage, the band above it and how
// many points short of it the percentage is. Mastery aims at Peak Mastery, a
// full 100%, and is short of it by what is left to 100.
func MasteryBand(pct float64) (band, next string, pointsShort float64) {
	var floor float64
	switch {
	case pct >= 100:
		return BandMastery, BandPeak, 0
	case pct >= 90:
		band, next, floor = BandMastery, BandPeak, 100
	case pct >= 80:
		band, next, floor = BandAdvanced, BandMastery, 90
	case pct >= 70:
		band, next, floor = BandProficient, BandAdvanced, 80
	case pct >= 60:
		band, next, floor = BandDeveloping, BandProficient, 70
	default:
		band, next, floor = BandFoundational, BandDeveloping, 60
	}
	return band, next, round(floor-pct, 1)
}

// A course needs this many results before their spread says anything (two
// results always look either steady or erratic); until then its baseline is
// still calibrating.
const minStabilityResults = 3

// StabilityCalibrating begins the stability label of a course with too few
// results to rate: "Calibrating baseline (2 results)".
const StabilityCalibrating = "Calibrating baseline"

func calibratingLabel(results int) string {
	if results == 1 {
		return StabilityCalibrating + " (1 result)"
	}
	return fmt.Sprintf("%s (%d results)", StabilityCalibrating, results)
}

// stabilityLabel describes a spread of percentages (a standard deviation, in
// points), calling a spread under 5 points steady.
func stabilityLabel(spread float64, steady string) string {
	switch {
	case spread < 5:
		return steady
	case spread < 12:
		return "Moderate"
	default:
		return "Fluctuating"
	}
}

// Where a subject's attendance rate comes from.
const (
	AttendanceSubject = "subject" // the course's own period records
	AttendanceDaily   = "daily"   // the homeroom register, when the course has none
)

// Assessment statuses, which govern who sees an assessment's results. A draft
// is seen by faculty alone. A published assessment is on students' calendars,
// but its marks reach students and parents (and report cards, ranks and
// analytics) only once it is completed, which releases its results.
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusCompleted = "completed"
)

// ValidStatus reports whether status is one of the assessment statuses.
func ValidStatus(status string) bool {
	switch status {
	case StatusDraft, StatusPublished, StatusCompleted:
		return true
	}
	return false
}

// AssessmentDetails are the parts of an assessment that can be changed once it
// is set; it is also the body that changes them.
type AssessmentDetails struct {
	Title            string         `json:"title"`
	AssessmentType   AssessmentType `json:"assessment_type"`
	TotalMarks       float64        `json:"total_marks"`
	PassingMarks     float64        `json:"passing_marks"`
	WeightPercentage float64        `json:"weight_percentage"` // 0 = 100
	AssessmentDate   string         `json:"assessment_date"`   // "YYYY-MM-DD"
}

// CreateAssessmentRequest sets an assessment of a course for one section, or
// for every section of the grade when section_id is null.
type CreateAssessmentRequest struct {
	AcademicTermID int32  `json:"academic_term_id"`
	GradeID        int32  `json:"grade_id"`
	SectionID      *int64 `json:"section_id"`
	CourseID       int32  `json:"course_id"`
	AssessmentDetails
}

// AssessmentStatusRequest moves an assessment to draft, published or completed.
type AssessmentStatusRequest struct {
	Status string `json:"status"`
}

// MarkEntryItem is one student's result. Marks are null for an absent student,
// or, with is_absent false, to clear (delete) a result entered by mistake. An
// absence may be excused, which leaves the assessment out of their standing.
type MarkEntryItem struct {
	StudentID     int64    `json:"student_id"`
	MarksObtained *float64 `json:"marks_obtained"`
	IsAbsent      bool     `json:"is_absent"`
	IsExcused     bool     `json:"is_excused"`
	Remarks       string   `json:"remarks"`
}

// SaveMarksRequest records results for an assessment; students left out are not changed.
type SaveMarksRequest struct {
	AssessmentID int64           `json:"assessment_id"`
	Marks        []MarkEntryItem `json:"marks"`
}

// TermSummary identifies an academic term.
type TermSummary struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

// CourseOption is a course that may be assessed in a section.
type CourseOption struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

// GradebookClass is a section with the courses the caller may assess in it.
type GradebookClass struct {
	SectionID   int64          `json:"section_id"`
	ClassName   string         `json:"class_name"`
	SectionName string         `json:"section_name"`
	GradeID     int32          `json:"grade_id"`
	GradeName   string         `json:"grade_name"`
	Courses     []CourseOption `json:"courses"`
}

// ClassesResponse lists a term's sections and their courses; teachers only get
// the courses they teach.
type ClassesResponse struct {
	Term     TermSummary      `json:"term"`
	Sections []GradebookClass `json:"sections"`
}

// AssessmentItem is an assessment with how far its grading has got.
type AssessmentItem struct {
	ID               int64          `json:"id"`
	AcademicTermID   int32          `json:"academic_term_id"`
	GradeID          int32          `json:"grade_id"`
	GradeName        string         `json:"grade_name"`
	SectionID        *int64         `json:"section_id"` // null = the whole grade
	ClassName        string         `json:"class_name"`
	SectionName      string         `json:"section_name"`
	CourseID         int32          `json:"course_id"`
	CourseName       string         `json:"course_name"`
	CourseCode       string         `json:"course_code"`
	Title            string         `json:"title"`
	AssessmentType   AssessmentType `json:"assessment_type"`
	TotalMarks       float64        `json:"total_marks"`
	PassingMarks     float64        `json:"passing_marks"`
	WeightPercentage float64        `json:"weight_percentage"`
	AssessmentDate   string         `json:"assessment_date"`
	Status           string         `json:"status"`
	StudentCount     int64          `json:"student_count"`
	GradedCount      int64          `json:"graded_count"`
	// Mean percentage of the students who sat it; null until someone has
	AveragePercentage *float64 `json:"average_percentage"`
}

// AssessmentsResponse lists a term's assessments, newest first.
type AssessmentsResponse struct {
	Term        TermSummary      `json:"term"`
	Assessments []AssessmentItem `json:"assessments"`
}

// RosterStudent is one student of an assessment with their result, if recorded.
type RosterStudent struct {
	StudentID       int64    `json:"student_id"`
	AdmissionNumber string   `json:"admission_number"`
	RollNumber      string   `json:"roll_number"`
	FullName        string   `json:"full_name"`
	ClassName       string   `json:"class_name"`
	ResultID        *int64   `json:"result_id"`
	MarksObtained   *float64 `json:"marks_obtained"`
	IsAbsent        bool     `json:"is_absent"`
	IsExcused       bool     `json:"is_excused"`
	Grade           string   `json:"grade"`  // "" until graded, "AB" when absent, "EX" when excused
	Passed          *bool    `json:"passed"` // null until a result, and for an excused absence
	Remarks         string   `json:"remarks"`
	GradedByName    *string  `json:"graded_by_name"`
	GradedAt        *string  `json:"graded_at"` // RFC 3339
}

// GradebookMetrics sums up an assessment's results. Averages are percentages of
// the students who sat it and are null until someone has.
type GradebookMetrics struct {
	TotalStudents     int            `json:"total_students"`
	Graded            int            `json:"graded"`
	Absent            int            `json:"absent"`
	Pending           int            `json:"pending"`
	Average           *float64       `json:"average"`
	Highest           *float64       `json:"highest"`
	Lowest            *float64       `json:"lowest"`
	PassingRate       *float64       `json:"passing_rate"`
	GradeDistribution map[string]int `json:"grade_distribution"`
}

// RosterResponse is an assessment's gradebook: its students, results and metrics.
type RosterResponse struct {
	Assessment AssessmentItem   `json:"assessment"`
	TermName   string           `json:"term_name"`
	Metrics    GradebookMetrics `json:"metrics"`
	Students   []RosterStudent  `json:"students"`
}

// SaveMarksResponse reports how many results were saved, with the gradebook as it now stands.
type SaveMarksResponse struct {
	Saved  int            `json:"saved"`
	Roster RosterResponse `json:"roster"`
}

// WardItem is a parent's child, offered as a choice on the parent's view.
type WardItem struct {
	StudentID int64   `json:"student_id"`
	FullName  string  `json:"full_name"`
	ClassName *string `json:"class_name"`
}

// AssessmentResultItem is a student's result in one assessment.
type AssessmentResultItem struct {
	AssessmentID     int64          `json:"assessment_id"`
	Title            string         `json:"title"`
	AssessmentType   AssessmentType `json:"assessment_type"`
	AssessmentDate   string         `json:"assessment_date"`
	MarksObtained    *float64       `json:"marks_obtained"`
	TotalMarks       float64        `json:"total_marks"`
	WeightPercentage float64        `json:"weight_percentage"`
	IsAbsent         bool           `json:"is_absent"`
	IsExcused        bool           `json:"is_excused"` // left out of the subject's standing
	Grade            string         `json:"grade"`
	Remarks          string         `json:"remarks"`
}

// SubjectResultItem is a student's standing in a course. Its percentage weighs
// each assessment by its weight; an absence counts as zero, and an excused one
// is left out, marks and all. A course whose every result is an excused
// absence has no standing (Excused) and is left out of the overall.
type SubjectResultItem struct {
	CourseID      int32   `json:"course_id"`
	CourseName    string  `json:"course_name"`
	CourseCode    string  `json:"course_code"`
	Credits       float64 `json:"credits"`
	MarksObtained float64 `json:"marks_obtained"`
	TotalMarks    float64 `json:"total_marks"`
	Percentage    float64 `json:"percentage"`
	Grade         string  `json:"grade"`
	GradePoint    float64 `json:"grade_point"`
	Passed        bool    `json:"passed"`
	Excused       bool    `json:"excused"` // every result excused; no percentage or grade
	// The latest remark a teacher left on one of its assessments, and which
	// assessment that was; not a remark on the subject as a whole
	Remarks           string                 `json:"remarks"`
	RemarksAssessment string                 `json:"remarks_assessment"`
	Assessments       []AssessmentResultItem `json:"assessments"` // newest first
}

// StudentReportCardResponse is a student's results in a term, or in every term
// when the institution has no current term.
type StudentReportCardResponse struct {
	StudentID       int64      `json:"student_id"`
	StudentName     string     `json:"student_name"`
	AdmissionNumber string     `json:"admission_number"`
	ClassName       string     `json:"class_name"`
	Wards           []WardItem `json:"wards,omitempty"` // parents only
	TermID          *int32     `json:"term_id"`
	TermName        string     `json:"term_name"`
	TotalMarks      float64    `json:"total_marks"`
	MaxMarks        float64    `json:"max_marks"`
	Percentage      float64    `json:"percentage"`
	OverallGrade    string     `json:"overall_grade"` // "" before any result
	GPA             float64    `json:"gpa"`           // credit-weighted, 4.0 scale
	ClassRank       int64      `json:"class_rank"`    // 0 when unranked
	RankTied        bool       `json:"rank_tied"`     // shared with another student
	// Unranked for having sat less than half the weight of the term's
	// released assessments, most of the rest excused
	RankWithheld bool                `json:"rank_withheld"`
	TotalCohort  int64               `json:"total_cohort"`
	Subjects     []SubjectResultItem `json:"subjects"`
}

// ModalityPerformance is how a student does in one kind of assessment.
type ModalityPerformance struct {
	AssessmentType  AssessmentType `json:"assessment_type"`
	AssessmentCount int64          `json:"assessment_count"`
	AverageScore    float64        `json:"average_score"` // weighted; an absence counts as zero
	HighestScore    float64        `json:"highest_score"`
	LearningStyle   string         `json:"learning_style"` // "Continuous Builder", "Recall Sprinter", ...
}

// SubjectSelfInsight is a student's standing in a course, measured against the
// mastery bands and their own results.
type SubjectSelfInsight struct {
	CourseID         int32   `json:"course_id"`
	Subject          string  `json:"subject"`
	Code             string  `json:"code"`
	Score            float64 `json:"score"`
	MasteryTier      string  `json:"mastery_tier"`
	ScoreVolatility  float64 `json:"score_volatility"` // standard deviation in points; 0 until there are three results
	StabilityLabel   string  `json:"stability_label"`  // "Very Stable", "Moderate", "Fluctuating", or "Calibrating baseline (2 results)"
	AssessmentsCount int     `json:"assessments_count"`
	TargetNextTier   string  `json:"target_next_tier"`    // BandPeak (100%) at Mastery
	PointsToNextTier float64 `json:"points_to_next_tier"` // 0 only at 100%
	// Percentage of sessions attended, late arrivals included; null without any records
	AttendanceRate  *float64 `json:"attendance_rate"`
	AttendanceBasis string   `json:"attendance_basis"` // AttendanceSubject, AttendanceDaily, or "" without records
}

// PersonalTrendPoint is a student's weighted percentage for a month of
// assessments, with their best single result of the month.
type PersonalTrendPoint struct {
	Label     string  `json:"label"` // "Nov 2026"
	Term      string  `json:"term"`
	Score     float64 `json:"score"`
	PeakScore float64 `json:"peak_score"`
}

// PerformanceAnalyticsResponse measures a student in a term against the
// mastery bands and their own record, never their classmates', and follows
// their scores month by month through it.
type PerformanceAnalyticsResponse struct {
	StudentID      int64      `json:"student_id"`
	StudentName    string     `json:"student_name"`
	ClassName      string     `json:"class_name"`
	Wards          []WardItem `json:"wards,omitempty"` // parents only
	TermID         *int32     `json:"term_id"`
	TermName       string     `json:"term_name"`
	OverallAverage float64    `json:"overall_average"`
	// Points gained (or lost) a month, as the slope of the trend's latest
	// months (GrowthMonths of them, at most three); 0 with fewer than two
	GrowthVelocity float64 `json:"growth_velocity"`
	GrowthMonths   int     `json:"growth_months"`
	// The mean spread of the subjects with three or more results, and what it
	// says ("High Stability", "Moderate", "Fluctuating"); "" with none
	ConsistencyRating string  `json:"consistency_rating"`
	ConsistencyScore  float64 `json:"consistency_score"`
	// The kind of assessment with the best average; "" before any result
	TopModality      AssessmentType `json:"top_modality"`
	TopModalityScore float64        `json:"top_modality_score"`
	// "2.4 pts to Advanced Band in Mathematics", for the subject nearest its
	// next band; at Mastery everywhere, the one nearest 100%
	TargetMilestone   string                `json:"target_milestone"`
	SubjectInsights   []SubjectSelfInsight  `json:"subject_insights"`
	ModalityBreakdown []ModalityPerformance `json:"modality_breakdown"` // best first
	ProgressionTrend  []PersonalTrendPoint  `json:"progression_trend"`  // the term's months, oldest first
}

// EvaluationStatus is where a student's sitting of an assessment stands.
type EvaluationStatus string

const (
	StatusGraded   EvaluationStatus = "graded"   // marks recorded
	StatusAbsent   EvaluationStatus = "absent"   // marked absent, scoring zero
	StatusExcused  EvaluationStatus = "excused"  // an excused absence, left out of their standing
	StatusPending  EvaluationStatus = "pending"  // held by today, nothing recorded yet
	StatusUpcoming EvaluationStatus = "upcoming" // not held yet
)

// FeedRecent narrows a test feed to the results published within the last 24 hours.
const FeedRecent = "recent"

// ValidFeedFilter reports whether a test feed can be narrowed to filter: an
// evaluation status, or FeedRecent.
func ValidFeedFilter(filter string) bool {
	switch EvaluationStatus(filter) {
	case StatusGraded, StatusAbsent, StatusExcused, StatusPending, StatusUpcoming, FeedRecent:
		return true
	}
	return false
}

// StudentTestItem is one assessment in a student's test feed, with their result
// or why there is none yet.
type StudentTestItem struct {
	AssessmentID     int64          `json:"assessment_id"`
	Title            string         `json:"title"`
	AssessmentType   AssessmentType `json:"assessment_type"`
	AssessmentDate   string         `json:"assessment_date"` // "YYYY-MM-DD"
	TotalMarks       float64        `json:"total_marks"`
	PassingMarks     float64        `json:"passing_marks"`
	WeightPercentage float64        `json:"weight_percentage"`
	CourseID         int32          `json:"course_id"`
	CourseName       string         `json:"course_name"`
	CourseCode       string         `json:"course_code"`
	// Whether the assessment's results are released. Until they are, students
	// and parents see no result at all (it reads as pending); faculty see it,
	// so they can check it before release.
	ResultsReleased  bool             `json:"results_released"`
	ResultID         *int64           `json:"result_id,omitempty"`
	MarksObtained    *float64         `json:"marks_obtained,omitempty"`
	Percentage       *float64         `json:"percentage,omitempty"`
	IsAbsent         bool             `json:"is_absent"`
	IsExcused        bool             `json:"is_excused"`       // an absence left out of their standing
	Grade            string           `json:"grade"`            // "" until graded, "AB" when absent, "EX" when excused
	Passed           *bool            `json:"passed,omitempty"` // false when absent; unset until a result, and when excused
	Remarks          string           `json:"remarks"`
	GradedAt         *string          `json:"graded_at,omitempty"` // RFC 3339
	GradedByName     *string          `json:"graded_by_name,omitempty"`
	EvaluationStatus EvaluationStatus `json:"evaluation_status"`
	IsRecent         bool             `json:"is_recent"` // published within the last 24 hours
}

// TestFeedSummary counts a test feed's assessments, before any status filter.
type TestFeedSummary struct {
	TotalTests    int `json:"total_tests"`
	GradedTests   int `json:"graded_tests"`
	PendingTests  int `json:"pending_tests"`
	AbsentTests   int `json:"absent_tests"`
	ExcusedTests  int `json:"excused_tests"`
	UpcomingTests int `json:"upcoming_tests"`
	NewThisWeek   int `json:"new_this_week"`
	// Mean percentage of the graded tests and unexcused absences (which score
	// zero, as on the report card); excused ones are left out. Unset before any.
	AverageScore *float64 `json:"average_score,omitempty"`
}

// How much of a student's results the viewer may see.
const (
	AccessFull    = "full"    // every course: the student, their parents, the class teacher, administrators
	AccessSubject = "subject" // only the courses a subject teacher teaches the student
)

// StudentTestFeedResponse is a student's assessments in a term, newest first.
type StudentTestFeedResponse struct {
	Access          string            `json:"access"` // AccessFull or AccessSubject
	StudentID       int64             `json:"student_id"`
	StudentName     string            `json:"student_name"`
	AdmissionNumber string            `json:"admission_number"`
	ClassName       string            `json:"class_name"`
	Wards           []WardItem        `json:"wards,omitempty"` // parents only
	TermID          *int32            `json:"term_id"`         // null when every term is shown
	TermName        string            `json:"term_name"`
	Summary         TestFeedSummary   `json:"summary"`
	Tests           []StudentTestItem `json:"tests"`
}

// The letter grades and mastery bands, in order, for distributions that list
// every one, held or not.
var (
	letterGrades = []string{"A+", "A", "B+", "B", "C", "F"}
	masteryBands = []string{BandFoundational, BandDeveloping, BandProficient, BandAdvanced, BandMastery}
)

// passingOverall is the overall percentage a student needs to pass: anything
// below is an F.
const passingOverall = 50

// SectionPerformanceSummary is how a section's students stand, as they are
// placed now. Averages are of the students with released results.
type SectionPerformanceSummary struct {
	SectionID     int64   `json:"section_id"`
	SectionName   string  `json:"section_name"`
	ClassName     string  `json:"class_name"`
	StudentCount  int64   `json:"student_count"`
	AssessedCount int64   `json:"assessed_count"`
	AverageScore  float64 `json:"average_score"`
}

// GradePerformanceSummary is how a grade's students stand, with its sections
// (and, when some students are in no section, a summary with no section_id).
type GradePerformanceSummary struct {
	GradeID       int32                       `json:"grade_id"`
	GradeName     string                      `json:"grade_name"`
	LevelOrder    int32                       `json:"level_order"`
	StudentCount  int64                       `json:"student_count"`
	AssessedCount int64                       `json:"assessed_count"`
	AverageScore  float64                     `json:"average_score"`
	GPA           float64                     `json:"gpa"`
	PassingRate   float64                     `json:"passing_rate"` // of the assessed, overall 50%+
	Sections      []SectionPerformanceSummary `json:"sections"`
}

// SubjectBenchmarkSummary is how the students taking a course stand in it.
// The scores are the students' course percentages, as on their report cards.
type SubjectBenchmarkSummary struct {
	CourseID        int32   `json:"course_id"`
	CourseName      string  `json:"course_name"`
	CourseCode      string  `json:"course_code"`
	Credits         float64 `json:"credits"`
	StudentCount    int64   `json:"student_count"`
	AverageScore    float64 `json:"average_score"`
	PassingRate     float64 `json:"passing_rate"` // reaching the course's weighted pass mark
	AssessmentCount int64   `json:"assessment_count"`
	HighestScore    float64 `json:"highest_score"`
	LowestScore     float64 `json:"lowest_score"`
}

// InstitutionalReportCardResponse sums up every active student's report card
// for a term (or every term when there is no current one): each student counts
// once, by their credit-weighted overall percentage and GPA.
type InstitutionalReportCardResponse struct {
	TermID            *int32                    `json:"term_id"`
	TermName          string                    `json:"term_name"`
	OverallAverage    float64                   `json:"overall_average"`
	OverallGPA        float64                   `json:"overall_gpa"`
	OverallGrade      string                    `json:"overall_grade"` // "" before any result
	TotalStudents     int64                     `json:"total_students"`
	AssessedStudents  int64                     `json:"assessed_students"`
	PassingRate       float64                   `json:"passing_rate"`
	GradeDistribution map[string]int            `json:"grade_distribution"` // students by overall letter grade
	Grades            []GradePerformanceSummary `json:"grades"`
	Subjects          []SubjectBenchmarkSummary `json:"subjects"`
}

// GradeMasterySummary is how a grade's assessed students spread across the
// mastery bands.
type GradeMasterySummary struct {
	GradeID             int32          `json:"grade_id"`
	GradeName           string         `json:"grade_name"`
	LevelOrder          int32          `json:"level_order"`
	AssessedCount       int64          `json:"assessed_count"`
	AverageScore        float64        `json:"average_score"`
	MasteryDistribution map[string]int `json:"mastery_distribution"`
}

// CohortTrendPoint is a month of students' results: the mean of each student's
// weighted percentage that month, and the score the top tenth reached.
type CohortTrendPoint struct {
	Label          string  `json:"label"` // "Nov 2026"
	AverageScore   float64 `json:"average_score"`
	TopDecileScore float64 `json:"top_decile_score"`
	StudentCount   int64   `json:"student_count"`
}

// InstitutionalAnalyticsResponse measures the student body (or a grade of it)
// against the mastery bands, by kind of assessment and month by month.
type InstitutionalAnalyticsResponse struct {
	TermID              *int32                `json:"term_id"`
	TermName            string                `json:"term_name"`
	GradeID             *int32                `json:"grade_id"` // null for every grade
	GradeName           string                `json:"grade_name"`
	TotalStudents       int64                 `json:"total_students"`
	AssessedStudents    int64                 `json:"assessed_students"`
	OverallAverage      float64               `json:"overall_average"`
	MasteryDistribution map[string]int        `json:"mastery_distribution"` // students by band
	MasteryPercentages  map[string]float64    `json:"mastery_percentages"`  // of the assessed
	GradeMastery        []GradeMasterySummary `json:"grade_mastery"`
	ModalityBreakdown   []ModalityPerformance `json:"modality_breakdown"` // best first
	ProgressionTrend    []CohortTrendPoint    `json:"progression_trend"`  // oldest first
	// The mean spread of students' courses with three or more results, and
	// what it says; "" with none
	ConsistencyRating string  `json:"consistency_rating"`
	ConsistencyScore  float64 `json:"consistency_score"`
}
