// Package dashboard gathers everything a signed-in account's dashboard shows
// in one request and one transaction, instead of one request (and pooled
// connection) per card.
package dashboard

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/attendance"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/gradebook"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/student"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/timetable"
)

const dateLayout = "2006-01-02"

// ErrNoCurrentTerm is returned, for a card, when the institution has no current term.
var ErrNoCurrentTerm = errors.New("the institution has no current term")

// Actor is the signed-in account a request is made by, taken from its token.
type Actor struct {
	InstitutionID int32
	UserID        int64
	Role          string
}

// Services are the domain services whose reads the dashboard gathers.
type Services struct {
	Students   *student.Service
	Staff      *staff.Service
	Attendance *attendance.Service
	Timetable  *timetable.Service
	Gradebook  *gradebook.Service
}

// Service builds dashboard summaries. Every read runs in a transaction scoped
// to the actor's institution, so row-level security binds them all.
type Service struct {
	pool *pgxpool.Pool
	svc  Services
}

// NewService creates a dashboard service over the domain services' reads.
func NewService(pool *pgxpool.Pool, services Services) *Service {
	return &Service{pool: pool, svc: services}
}

// Summary gathers the actor's dashboard for a date, as it stands at now, in a
// single transaction: the school's for administrators and staff, a teacher's
// own, or a learner's for a student (always their own; studentID is ignored)
// or a parent (the child studentID names, else their first). A custom role has
// no dashboard, and nothing is read for it.
//
// A card whose reads fail is left null, alone. Only a learner who cannot be
// resolved fails the whole summary, as every learner card is about them: with
// gradebook.ErrInvalidReference when studentID is not the parent's child, or
// gradebook.ErrNoReportCard when the account has no student or children.
func (s *Service) Summary(ctx context.Context, actor Actor, date time.Time, studentID *int64, now time.Time) (*Summary, error) {
	resp := &Summary{Role: actor.Role, Date: date.Format(dateLayout)}
	switch actor.Role {
	case "admin", "staff", "teacher", "student", "parent":
		resp.Supported = true
	default:
		return resp, nil
	}

	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		switch actor.Role {
		case "admin", "staff":
			resp.School = s.school(ctx, tx, actor, date)
		case "teacher":
			resp.Teacher = s.teacher(ctx, tx, actor, date, now)
		default:
			learner, err := s.learner(ctx, tx, actor, date, studentID, now)
			if err != nil {
				return err
			}
			resp.Learner = learner
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// card runs one card's reads in a savepoint of tx, so a card that fails, even
// in the database, leaves the transaction usable for the next. It returns nil
// for a card that failed, after logging why.
func card[T any](ctx context.Context, tx pgx.Tx, name string, load func(tx pgx.Tx) (*T, error)) *T {
	sp, err := tx.Begin(ctx)
	if err != nil {
		slog.WarnContext(ctx, "dashboard card skipped", "card", name, "error", err)
		return nil
	}
	v, err := load(sp)
	if err == nil {
		err = sp.Commit(ctx)
	}
	if err != nil {
		_ = sp.Rollback(ctx)
		level := slog.LevelWarn
		if isDomainError(err) {
			// An expected gap, such as a school between terms
			level = slog.LevelDebug
		}
		slog.Log(ctx, level, "dashboard card unavailable", "card", name, "error", err)
		return nil
	}
	return v
}

// isDomainError reports whether err is a refusal or gap the domain services
// expect (and their handlers answer with a 4xx), not a failure.
func isDomainError(err error) bool {
	for _, target := range []error{
		ErrNoCurrentTerm,
		attendance.ErrTermNotFound, attendance.ErrNoHistory, attendance.ErrStudentNotFound, attendance.ErrInvalidReference,
		timetable.ErrTermNotFound, timetable.ErrNoTimetable, timetable.ErrInvalidReference,
		gradebook.ErrTermNotFound, gradebook.ErrNoReportCard, gradebook.ErrStudentNotFound,
		gradebook.ErrInvalidReference, gradebook.ErrClassTeacherOnly, gradebook.ErrAdminOnly,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// school is the school's day and standing.
func (s *Service) school(ctx context.Context, tx pgx.Tx, actor Actor, date time.Time) *SchoolSummary {
	inst := actor.InstitutionID
	out := &SchoolSummary{}
	out.StudentStats = card(ctx, tx, "student_stats", func(tx pgx.Tx) (*student.StudentStatsResponse, error) {
		return s.svc.Students.InTx(tx).Stats(ctx, inst)
	})
	out.StaffStats = card(ctx, tx, "staff_stats", func(tx pgx.Tx) (*staff.StaffStatsResponse, error) {
		return s.svc.Staff.InTx(tx).Stats(ctx, inst)
	})
	out.AttendanceStats = card(ctx, tx, "attendance_stats", func(tx pgx.Tx) (*attendance.StatsResponse, error) {
		return s.svc.Attendance.InTx(tx).GetStats(ctx, inst, date, nil)
	})
	out.SectionsSummary = card(ctx, tx, "sections_summary", func(tx pgx.Tx) (*attendance.SectionsSummaryResponse, error) {
		return s.svc.Attendance.InTx(tx).ListSectionsSummary(ctx, attendance.Actor(actor), date, nil, nil)
	})
	out.AtRisk = card(ctx, tx, "at_risk", func(tx pgx.Tx) (*AtRiskSummary, error) {
		return atRisk(ctx, db.New(tx), inst)
	})

	// The report card and analytics share one load of the cohort
	type overview struct {
		report    *InstitutionalReport
		analytics *InstitutionalAnalytics
	}
	if ov := card(ctx, tx, "institutional_overview", func(tx pgx.Tx) (*overview, error) {
		report, analytics, err := s.svc.Gradebook.InTx(tx).SchoolOverview(ctx, gradebook.Actor(actor))
		if err != nil {
			return nil, err
		}
		return &overview{report: institutionalReport(report), analytics: institutionalAnalytics(analytics)}, nil
	}); ov != nil {
		out.InstitutionalReport, out.InstitutionalAnalytics = ov.report, ov.analytics
	}
	return out
}

// atRisk is the current term's lowest-attending students, with their number.
func atRisk(ctx context.Context, q *db.Queries, institutionID int32) (*AtRiskSummary, error) {
	term, err := currentTerm(ctx, q, institutionID)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListDashboardAtRisk(ctx, db.ListDashboardAtRiskParams{InstitutionID: institutionID, AcademicTermID: term.ID})
	if err != nil {
		return nil, fmt.Errorf("failed to list at-risk students: %w", err)
	}
	out := &AtRiskSummary{
		Term:     attendance.TermSummary{ID: term.ID, Name: term.Name, IsCurrent: term.IsCurrent},
		Students: make([]attendance.AtRiskStudent, 0, len(rows)),
	}
	for _, row := range rows {
		out.Total = row.TotalAtRisk
		out.Students = append(out.Students, attendance.AtRiskStudent{
			StudentID:            row.StudentID,
			AdmissionNumber:      row.AdmissionNumber,
			RollNumber:           row.RollNumber,
			FullName:             row.StudentName,
			ClassName:            row.ClassName,
			SectionName:          row.SectionName,
			TotalDays:            row.TotalDays,
			AbsentDays:           row.AbsentDays,
			LateDays:             row.LateDays,
			ExcusedDays:          row.ExcusedDays,
			AttendancePercentage: row.AttendancePercentage,
		})
	}
	return out, nil
}

// institutionalReport is the headline of a school report card, with its
// placed grades lowest level first.
func institutionalReport(r *gradebook.InstitutionalReportCardResponse) *InstitutionalReport {
	out := &InstitutionalReport{
		TermID:           r.TermID,
		TermName:         r.TermName,
		OverallAverage:   r.OverallAverage,
		OverallGPA:       r.OverallGPA,
		OverallGrade:     r.OverallGrade,
		TotalStudents:    r.TotalStudents,
		AssessedStudents: r.AssessedStudents,
		PassingRate:      r.PassingRate,
		Grades:           []GradeStanding{},
	}
	for _, g := range r.Grades {
		if g.StudentCount == 0 {
			continue
		}
		out.Grades = append(out.Grades, GradeStanding{
			GradeID: g.GradeID, GradeName: g.GradeName, LevelOrder: g.LevelOrder,
			StudentCount: g.StudentCount, AssessedCount: g.AssessedCount,
			AverageScore: g.AverageScore, GPA: g.GPA, PassingRate: g.PassingRate,
		})
	}
	slices.SortStableFunc(out.Grades, func(a, b GradeStanding) int { return cmp.Compare(a.LevelOrder, b.LevelOrder) })
	out.Grades = out.Grades[:min(len(out.Grades), gradeRowsShown)]
	return out
}

// institutionalAnalytics is the mastery bands and trajectory of school analytics.
func institutionalAnalytics(a *gradebook.InstitutionalAnalyticsResponse) *InstitutionalAnalytics {
	return &InstitutionalAnalytics{
		TermID:              a.TermID,
		TermName:            a.TermName,
		AssessedStudents:    a.AssessedStudents,
		MasteryDistribution: a.MasteryDistribution,
		MasteryPercentages:  a.MasteryPercentages,
		ProgressionTrend:    a.ProgressionTrend,
	}
}

// teacher is a teacher's day, sections and grading.
func (s *Service) teacher(ctx context.Context, tx pgx.Tx, actor Actor, date, now time.Time) *TeacherSummary {
	inst := actor.InstitutionID
	out := &TeacherSummary{}
	out.ActiveSession = card(ctx, tx, "active_session", func(tx pgx.Tx) (*attendance.ActiveSessionResponse, error) {
		return s.svc.Attendance.InTx(tx).GetActiveSession(ctx, inst, actor.UserID, now)
	})
	out.MyDayTimetable = card(ctx, tx, "my_day_timetable", func(tx pgx.Tx) (*timetable.DayTimetableResponse, error) {
		return s.svc.Timetable.InTx(tx).MyDayTimetable(ctx, inst, actor.UserID, actor.Role, date, nil, now)
	})
	out.SectionsSummary = card(ctx, tx, "sections_summary", func(tx pgx.Tx) (*attendance.SectionsSummaryResponse, error) {
		return s.svc.Attendance.InTx(tx).ListSectionsSummary(ctx, attendance.Actor(actor), date, nil, nil)
	})
	out.Assessments = card(ctx, tx, "assessments", func(tx pgx.Tx) (*TeacherAssessments, error) {
		return teacherAssessments(ctx, db.New(tx), actor)
	})
	return out
}

// teacherAssessments tallies the teacher's assessments in the current term.
func teacherAssessments(ctx context.Context, q *db.Queries, actor Actor) (*TeacherAssessments, error) {
	term, err := currentTerm(ctx, q, actor.InstitutionID)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListDashboardTeacherAssessments(ctx, db.ListDashboardTeacherAssessmentsParams{
		InstitutionID:  actor.InstitutionID,
		AcademicTermID: term.ID,
		TeacherID:      actor.UserID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list assessments: %w", err)
	}
	out := &TeacherAssessments{
		Term:         gradebook.TermSummary{ID: term.ID, Name: term.Name},
		Queue:        []gradebook.AssessmentItem{},
		RecentGraded: []gradebook.AssessmentItem{},
	}
	type queued struct {
		rank int64
		item gradebook.AssessmentItem
	}
	var queue []queued
	for i, row := range rows {
		if i == 0 {
			// Every row carries the tallies
			out.Total, out.Draft, out.Published, out.Completed = row.TotalAssessments, row.DraftAssessments, row.PublishedAssessments, row.CompletedAssessments
			out.Open = row.DraftAssessments + row.PublishedAssessments
			out.Graded = row.GradedAssessments
			if row.GradedAssessments > 0 {
				avg := round1(row.GradedMean)
				out.GradedAverage = &avg
			}
		}
		item := assessmentItem(row)
		if row.InQueue {
			queue = append(queue, queued{rank: row.QueueRank, item: item})
		}
		if row.InChart {
			out.RecentGraded = append(out.RecentGraded, item)
		}
	}
	slices.SortFunc(queue, func(a, b queued) int { return cmp.Compare(a.rank, b.rank) })
	for _, q := range queue {
		out.Queue = append(out.Queue, q.item)
	}
	return out, nil
}

// assessmentItem is an assessment as the gradebook lists it.
func assessmentItem(row db.ListDashboardTeacherAssessmentsRow) gradebook.AssessmentItem {
	item := gradebook.AssessmentItem{
		ID:               row.ID,
		AcademicTermID:   row.AcademicTermID,
		GradeID:          row.GradeID,
		GradeName:        row.GradeName,
		ClassName:        row.ClassName,
		SectionName:      row.SectionName,
		CourseID:         row.CourseID,
		CourseName:       row.CourseName,
		CourseCode:       row.CourseCode,
		Title:            row.Title,
		AssessmentType:   gradebook.AssessmentType(row.AssessmentType),
		TotalMarks:       row.TotalMarks,
		PassingMarks:     row.PassingMarks,
		WeightPercentage: row.WeightPercentage,
		AssessmentDate:   row.AssessmentDate.Time.Format(dateLayout),
		Status:           row.Status,
		StudentCount:     row.StudentCount,
		GradedCount:      row.GradedCount,
	}
	if row.SectionID.Valid {
		item.SectionID = &row.SectionID.Int64
	}
	if row.GradedCount > 0 {
		avg := row.AveragePercentage
		item.AveragePercentage = &avg
	}
	return item
}

// learner is one learner's attendance, results and day. The learner is
// resolved once, as the gradebook resolves them, and every card is about them.
func (s *Service) learner(ctx context.Context, tx pgx.Tx, actor Actor, date time.Time, studentID *int64, now time.Time) (*LearnerSummary, error) {
	if actor.Role != "parent" {
		// A student only ever sees themselves
		studentID = nil
	}
	gbActor := gradebook.Actor(actor)
	l, err := s.svc.Gradebook.InTx(tx).ResolveLearner(ctx, gbActor, studentID)
	if err != nil {
		return nil, err
	}
	id := l.StudentID()
	var chosen *int64
	if actor.Role == "parent" {
		// The other domains name the same child, and check again that it is theirs
		chosen = &id
	}
	out := &LearnerSummary{
		Wards:           l.Wards(),
		ActiveStudentID: id,
		StudentName:     l.FullName(),
		ClassName:       l.ClassName(),
	}
	if out.Wards == nil {
		out.Wards = []gradebook.WardItem{}
	}

	out.AttendanceSummary = card(ctx, tx, "attendance_summary", func(tx pgx.Tx) (*attendance.HistorySummary, error) {
		history, err := s.svc.Attendance.InTx(tx).MyHistory(ctx, attendance.Actor(actor), chosen, nil)
		if err != nil {
			return nil, err
		}
		return &history.Summary, nil
	})
	report := card(ctx, tx, "report_card_summary", func(tx pgx.Tx) (*gradebook.StudentReportCardResponse, error) {
		return s.svc.Gradebook.InTx(tx).LearnerReportCard(ctx, gbActor, l)
	})
	if report != nil {
		out.ReportCard = learnerReportCard(report)
	}
	out.Performance = card(ctx, tx, "performance_summary", func(tx pgx.Tx) (*LearnerPerformance, error) {
		// Built on the report card above when it loaded
		analytics, err := s.svc.Gradebook.InTx(tx).LearnerAnalytics(ctx, gbActor, l, report)
		if err != nil {
			return nil, err
		}
		return learnerPerformance(analytics), nil
	})
	out.TestFeed = card(ctx, tx, "test_feed_summary", func(tx pgx.Tx) (*LearnerTestFeed, error) {
		feed, err := s.svc.Gradebook.InTx(tx).LearnerTestFeed(ctx, gbActor, l)
		if err != nil {
			return nil, err
		}
		return learnerTestFeed(feed), nil
	})
	out.MyDayTimetable = card(ctx, tx, "my_day_timetable", func(tx pgx.Tx) (*timetable.DayTimetableResponse, error) {
		day, err := s.svc.Timetable.InTx(tx).MyDayTimetable(ctx, actor.InstitutionID, actor.UserID, actor.Role, date, chosen, now)
		if err != nil {
			return nil, err
		}
		// The summary lists the children once, above
		day.Wards = nil
		return day, nil
	})
	return out, nil
}

// learnerReportCard is the headline of a report card, with its best graded subjects.
func learnerReportCard(r *gradebook.StudentReportCardResponse) *LearnerReportCard {
	out := &LearnerReportCard{
		TermID:       r.TermID,
		TermName:     r.TermName,
		Percentage:   r.Percentage,
		OverallGrade: r.OverallGrade,
		GPA:          r.GPA,
		ClassRank:    r.ClassRank,
		RankTied:     r.RankTied,
		RankWithheld: r.RankWithheld,
		TotalCohort:  r.TotalCohort,
		SubjectCount: len(r.Subjects),
		Subjects:     []SubjectStanding{},
	}
	for _, sub := range r.Subjects {
		if sub.Excused {
			continue
		}
		out.Subjects = append(out.Subjects, SubjectStanding{
			CourseID: sub.CourseID, CourseName: sub.CourseName, CourseCode: sub.CourseCode,
			Percentage: sub.Percentage, Grade: sub.Grade,
		})
	}
	out.GradedSubjectCount = len(out.Subjects)
	// Best first, as the analytics' insights below, so the two name the same subjects
	slices.SortStableFunc(out.Subjects, func(a, b SubjectStanding) int {
		return cmp.Or(cmp.Compare(b.Percentage, a.Percentage), cmp.Compare(a.CourseID, b.CourseID))
	})
	out.Subjects = out.Subjects[:min(len(out.Subjects), subjectsShown)]
	return out
}

// learnerPerformance is the headline of analytics, with the best subjects.
func learnerPerformance(a *gradebook.PerformanceAnalyticsResponse) *LearnerPerformance {
	insights := slices.Clone(a.SubjectInsights)
	slices.SortStableFunc(insights, func(x, y gradebook.SubjectSelfInsight) int {
		return cmp.Or(cmp.Compare(y.Score, x.Score), cmp.Compare(x.CourseID, y.CourseID))
	})
	return &LearnerPerformance{
		TermID:           a.TermID,
		TermName:         a.TermName,
		OverallAverage:   a.OverallAverage,
		GrowthVelocity:   a.GrowthVelocity,
		GrowthMonths:     a.GrowthMonths,
		TargetMilestone:  a.TargetMilestone,
		ProgressionTrend: a.ProgressionTrend,
		SubjectCount:     len(insights),
		SubjectInsights:  insights[:min(len(insights), subjectsShown)],
	}
}

// feedOrder ranks a test by what it holds: results first, then what awaits
// grading, then what is still to come.
var feedOrder = map[gradebook.EvaluationStatus]int{
	gradebook.StatusGraded:   1,
	gradebook.StatusAbsent:   1,
	gradebook.StatusExcused:  1,
	gradebook.StatusPending:  2,
	gradebook.StatusUpcoming: 3,
}

// learnerTestFeed is a feed's tally, with its few tests most worth a look:
// new results first, then by feedOrder, newest first within each.
func learnerTestFeed(f *gradebook.StudentTestFeedResponse) *LearnerTestFeed {
	tests := slices.Clone(f.Tests)
	// The feed lists tests newest first, which a stable sort keeps within each rank
	slices.SortStableFunc(tests, func(a, b gradebook.StudentTestItem) int {
		return cmp.Or(
			cmp.Compare(boolRank(b.IsRecent), boolRank(a.IsRecent)),
			cmp.Compare(feedOrder[a.EvaluationStatus], feedOrder[b.EvaluationStatus]),
		)
	})
	return &LearnerTestFeed{
		TermID:   f.TermID,
		TermName: f.TermName,
		Summary:  f.Summary,
		Tests:    tests[:min(len(tests), testsShown)],
	}
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// currentTerm is the institution's current term.
func currentTerm(ctx context.Context, q *db.Queries, institutionID int32) (db.GetCurrentAcademicTermRow, error) {
	term, err := q.GetCurrentAcademicTerm(ctx, institutionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return term, ErrNoCurrentTerm
	}
	if err != nil {
		return term, fmt.Errorf("failed to fetch current term: %w", err)
	}
	return term, nil
}

// round1 rounds to one decimal place, as the gradebook's means are.
func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
