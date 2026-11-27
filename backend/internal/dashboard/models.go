package dashboard

import (
	"github.com/RahulKeyath/class-room-management-system/backend/internal/attendance"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/gradebook"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/student"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/timetable"
)

// The most rows a card lists, however large the school.
// The at-risk, grading-queue and chart limits are the LIMITs of the queries in
// sql/queries/dashboard.sql.
const (
	atRiskShown    = 5
	queueShown     = 5
	chartShown     = 8
	testsShown     = 5
	subjectsShown  = 6
	gradeRowsShown = 6
)

// Summary is everything the signed-in account's dashboard shows, gathered in
// one transaction. Exactly one of School, Teacher and Learner is set for a
// standard role; a custom role is not supported and gets none.
//
// Within a portal, a card's field is null when its figures could not be
// loaded (no current term, say); the other cards are unaffected.
type Summary struct {
	Role      string          `json:"role"`
	Supported bool            `json:"supported"`
	Date      string          `json:"date"` // "YYYY-MM-DD"
	School    *SchoolSummary  `json:"school,omitempty"`
	Teacher   *TeacherSummary `json:"teacher,omitempty"`
	Learner   *LearnerSummary `json:"learner,omitempty"`
}

// SchoolSummary is the school's day and standing, for administrators and staff.
type SchoolSummary struct {
	StudentStats           *student.StudentStatsResponse       `json:"student_stats"`
	StaffStats             *staff.StaffStatsResponse           `json:"staff_stats"`
	AttendanceStats        *attendance.StatsResponse           `json:"attendance_stats"`
	SectionsSummary        *attendance.SectionsSummaryResponse `json:"sections_summary"`
	AtRisk                 *AtRiskSummary                      `json:"at_risk"`
	InstitutionalReport    *InstitutionalReport                `json:"institutional_report"`
	InstitutionalAnalytics *InstitutionalAnalytics             `json:"institutional_analytics"`
}

// AtRiskSummary is the current term's chronically absent students: the lowest
// attending few, and how many there are in all.
type AtRiskSummary struct {
	Term     attendance.TermSummary     `json:"term"`
	Students []attendance.AtRiskStudent `json:"students"` // lowest attendance first, at most atRiskShown
	Total    int64                      `json:"total"`
}

// InstitutionalReport is the headline of the school's report card for the
// current term (else every term), with its grades.
type InstitutionalReport struct {
	TermID           *int32          `json:"term_id"`
	TermName         string          `json:"term_name"`
	OverallAverage   float64         `json:"overall_average"`
	OverallGPA       float64         `json:"overall_gpa"`
	OverallGrade     string          `json:"overall_grade"` // "" before any result
	TotalStudents    int64           `json:"total_students"`
	AssessedStudents int64           `json:"assessed_students"`
	PassingRate      float64         `json:"passing_rate"`
	Grades           []GradeStanding `json:"grades"` // grades with students, lowest level first, at most gradeRowsShown
}

// GradeStanding is how a grade's students stand.
type GradeStanding struct {
	GradeID       int32   `json:"grade_id"`
	GradeName     string  `json:"grade_name"`
	LevelOrder    int32   `json:"level_order"`
	StudentCount  int64   `json:"student_count"`
	AssessedCount int64   `json:"assessed_count"`
	AverageScore  float64 `json:"average_score"`
	GPA           float64 `json:"gpa"`
	PassingRate   float64 `json:"passing_rate"`
}

// InstitutionalAnalytics is how the student body spreads across the mastery
// bands, and its month-by-month trajectory, in the current term (else every term).
type InstitutionalAnalytics struct {
	TermID              *int32                       `json:"term_id"`
	TermName            string                       `json:"term_name"`
	AssessedStudents    int64                        `json:"assessed_students"`
	MasteryDistribution map[string]int               `json:"mastery_distribution"`
	MasteryPercentages  map[string]float64           `json:"mastery_percentages"`
	ProgressionTrend    []gradebook.CohortTrendPoint `json:"progression_trend"` // oldest first
}

// TeacherSummary is a teacher's day, sections and grading.
type TeacherSummary struct {
	ActiveSession   *attendance.ActiveSessionResponse   `json:"active_session"`
	MyDayTimetable  *timetable.DayTimetableResponse     `json:"my_day_timetable"`
	SectionsSummary *attendance.SectionsSummaryResponse `json:"sections_summary"`
	Assessments     *TeacherAssessments                 `json:"assessments"`
}

// TeacherAssessments tallies a teacher's assessments in the current term,
// with the head of their grading queue and their latest results.
type TeacherAssessments struct {
	Term  gradebook.TermSummary `json:"term"`
	Total int64                 `json:"total"`
	// Draft and published assessments still to grade or publish
	Open      int64 `json:"open"`
	Draft     int64 `json:"draft"`
	Published int64 `json:"published"`
	Completed int64 `json:"completed"`
	// Assessments with results recorded, and the mean of their class averages
	Graded        int64    `json:"graded"`
	GradedAverage *float64 `json:"graded_average"`
	// Work still to do first, then completed, newest first within each; at most queueShown
	Queue []gradebook.AssessmentItem `json:"queue"`
	// The latest with results, newest first; at most chartShown
	RecentGraded []gradebook.AssessmentItem `json:"recent_graded"`
}

// LearnerSummary is one learner's attendance, results and day: a student's
// own, or a parent's chosen child's.
type LearnerSummary struct {
	Wards             []gradebook.WardItem            `json:"wards"` // a parent's children; empty for a student
	ActiveStudentID   int64                           `json:"active_student_id"`
	StudentName       string                          `json:"student_name"`
	ClassName         string                          `json:"class_name"`
	AttendanceSummary *attendance.HistorySummary      `json:"attendance_summary"`
	ReportCard        *LearnerReportCard              `json:"report_card_summary"`
	Performance       *LearnerPerformance             `json:"performance_summary"`
	TestFeed          *LearnerTestFeed                `json:"test_feed_summary"`
	MyDayTimetable    *timetable.DayTimetableResponse `json:"my_day_timetable"`
}

// LearnerReportCard is the headline of a learner's report card, with their
// best subjects.
type LearnerReportCard struct {
	TermID       *int32  `json:"term_id"`
	TermName     string  `json:"term_name"`
	Percentage   float64 `json:"percentage"`
	OverallGrade string  `json:"overall_grade"` // "" before any result
	GPA          float64 `json:"gpa"`
	ClassRank    int64   `json:"class_rank"` // 0 when unranked
	RankTied     bool    `json:"rank_tied"`
	RankWithheld bool    `json:"rank_withheld"`
	TotalCohort  int64   `json:"total_cohort"`
	SubjectCount int     `json:"subject_count"`
	// Subjects with a standing: not every result excused
	GradedSubjectCount int               `json:"graded_subject_count"`
	Subjects           []SubjectStanding `json:"subjects"` // graded subjects, best first, at most subjectsShown
}

// SubjectStanding is a learner's standing in one subject.
type SubjectStanding struct {
	CourseID   int32   `json:"course_id"`
	CourseName string  `json:"course_name"`
	CourseCode string  `json:"course_code"`
	Percentage float64 `json:"percentage"`
	Grade      string  `json:"grade"`
}

// LearnerPerformance is the headline of a learner's analytics.
type LearnerPerformance struct {
	TermID           *int32                         `json:"term_id"`
	TermName         string                         `json:"term_name"`
	OverallAverage   float64                        `json:"overall_average"`
	GrowthVelocity   float64                        `json:"growth_velocity"`
	GrowthMonths     int                            `json:"growth_months"`
	TargetMilestone  string                         `json:"target_milestone"`
	ProgressionTrend []gradebook.PersonalTrendPoint `json:"progression_trend"` // oldest first
	SubjectCount     int                            `json:"subject_count"`
	SubjectInsights  []gradebook.SubjectSelfInsight `json:"subject_insights"` // best first, at most subjectsShown
}

// LearnerTestFeed is the tally of a learner's tests this term, with the few
// most worth a look.
type LearnerTestFeed struct {
	TermID   *int32                    `json:"term_id"`
	TermName string                    `json:"term_name"`
	Summary  gradebook.TestFeedSummary `json:"summary"`
	// New results first, then other results, then pending, then upcoming;
	// newest first within each; at most testsShown
	Tests []gradebook.StudentTestItem `json:"tests"`
}
