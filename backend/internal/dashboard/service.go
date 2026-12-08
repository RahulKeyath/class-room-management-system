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
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/student"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/timetable"
)

const dateLayout = "2006-01-02"

// ErrNoCurrentTerm is returned, for a card, when the institution has no current term.
var ErrNoCurrentTerm = errors.New("the institution has no current term")

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

// Which permissions bring which part of the dashboard. A card is read only
// for an actor whose role grants what the card's own route needs.
var (
	// The school's figures: any one of these brings the cards it permits
	schoolPermissions = []rbac.Permission{
		rbac.StudentsView, rbac.StudentsEdit, rbac.StaffView, rbac.StaffEdit,
		rbac.AttendanceEdit, rbac.GradebookOversight,
	}
	// Teaching delivery brings the actor's own classes
	teachingPermissions = []rbac.Permission{rbac.AttendanceMark, rbac.AcademicsGrades, rbac.SyllabusDeliver}
	// School-wide oversight, which makes the teaching cards wait on actual teaching
	oversightPermissions = []rbac.Permission{rbac.AttendanceEdit, rbac.GradebookOversight}
	// Self-service brings the account's own learner (or its ward). Not
	// academics.timetable_self, which teaching roles hold for their own week
	learnerPermissions   = []rbac.Permission{rbac.AttendanceSelf, rbac.GradebookSelf, rbac.SyllabusSelf}
	timetablePermissions = []rbac.Permission{
		rbac.AcademicsTimetableSelf, rbac.AcademicsTimetable, rbac.AcademicsTimetableManage,
	}
)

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
// single transaction, from what the actor's role grants (whatever the role is
// called):
//
//   - School: with any school permission, the cards those permissions open;
//   - Teacher: with teaching delivery, the actor's own classes (for an actor
//     who also oversees the school, only once they teach something);
//   - Learner: with self-service, the account's own student profile, or the
//     linked ward studentID names (else their first); studentID is ignored
//     for a student.
//
// Supported is false, and nothing is read, for a role that grants none of
// these. A card whose reads fail is left null, alone. Only a learner who
// cannot be resolved fails the whole summary, as every learner card is about
// them (gradebook.ErrInvalidReference when studentID is not the account's
// ward, gradebook.ErrNoReportCard when it has no student profile or wards),
// and only when nothing else is shown.
func (s *Service) Summary(ctx context.Context, actor Actor, date time.Time, studentID *int64, now time.Time) (*Summary, error) {
	resp := &Summary{Role: actor.Role, Date: date.Format(dateLayout)}
	school := actor.HasAny(schoolPermissions...)
	teaching := actor.HasAny(teachingPermissions...)
	learning := actor.HasAny(learnerPermissions...)
	if !school && !teaching && !learning {
		return resp, nil
	}
	resp.Supported = true

	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		if school {
			resp.School = s.school(ctx, tx, actor, date)
		}
		if teaching {
			show := !actor.HasAny(oversightPermissions...)
			if !show {
				// Oversight already shows every class; the actor's own come
				// on top only when they teach
				teaches, err := db.New(tx).UserHasTeachingAssignments(ctx, db.UserHasTeachingAssignmentsParams{
					UserID: actor.UserID, InstitutionID: actor.InstitutionID,
				})
				if err != nil {
					return fmt.Errorf("failed to check teaching assignments: %w", err)
				}
				show = teaches
			}
			if show {
				resp.Teacher = s.teacher(ctx, tx, actor, date, now)
			}
		}
		if learning {
			learner, err := s.learner(ctx, tx, actor, date, studentID, now)
			switch {
			case err == nil:
				resp.Learner = learner
			case (resp.School != nil || resp.Teacher != nil) && errors.Is(err, gradebook.ErrNoReportCard):
				// A staff account with self-service that is nobody's learner
			default:
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	resp.Supported = resp.School != nil || resp.Teacher != nil || resp.Learner != nil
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
		attendance.ErrNotAssigned, attendance.ErrOversightOnly,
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

// school is the school's day and standing: each card only for an actor whose
// role grants what the card's own page needs, and null otherwise.
func (s *Service) school(ctx context.Context, tx pgx.Tx, actor Actor, date time.Time) *SchoolSummary {
	inst := actor.InstitutionID
	out := &SchoolSummary{}
	if actor.HasAny(rbac.StudentsView, rbac.StudentsEdit) {
		out.StudentStats = card(ctx, tx, "student_stats", func(tx pgx.Tx) (*student.StudentStatsResponse, error) {
			return s.svc.Students.InTx(tx).Stats(ctx, inst)
		})
	}
	if actor.HasAny(rbac.StaffView, rbac.StaffEdit) {
		out.StaffStats = card(ctx, tx, "staff_stats", func(tx pgx.Tx) (*staff.StaffStatsResponse, error) {
			return s.svc.Staff.InTx(tx).Stats(ctx, inst)
		})
	}
	if actor.Has(rbac.AttendanceEdit) {
		out.AttendanceStats = card(ctx, tx, "attendance_stats", func(tx pgx.Tx) (*attendance.StatsResponse, error) {
			return s.svc.Attendance.InTx(tx).GetStats(ctx, actor, date, nil)
		})
		out.SectionsSummary = card(ctx, tx, "sections_summary", func(tx pgx.Tx) (*attendance.SectionsSummaryResponse, error) {
			return s.svc.Attendance.InTx(tx).ListSectionsSummary(ctx, actor, date, nil, nil)
		})
		out.AtRisk = card(ctx, tx, "at_risk", func(tx pgx.Tx) (*AtRiskSummary, error) {
			return atRisk(ctx, db.New(tx), inst)
		})
	}

	if actor.Has(rbac.GradebookOversight) {
		// The report card and analytics share one load of the cohort
		type overview struct {
			report    *InstitutionalReport
			analytics *InstitutionalAnalytics
		}
		if ov := card(ctx, tx, "institutional_overview", func(tx pgx.Tx) (*overview, error) {
			report, analytics, err := s.svc.Gradebook.InTx(tx).SchoolOverview(ctx, actor)
			if err != nil {
				return nil, err
			}
			return &overview{report: institutionalReport(report), analytics: institutionalAnalytics(analytics)}, nil
		}); ov != nil {
			out.InstitutionalReport, out.InstitutionalAnalytics = ov.report, ov.analytics
		}
	}
	return out
}

// ownClasses is the actor as their own teaching shows them: without the
// school-wide oversight that would widen "my sections" to every section.
func ownClasses(actor Actor) Actor {
	own := actor
	own.Permissions = make(rbac.Set, len(actor.Permissions))
	for p := range actor.Permissions {
		if p != rbac.AttendanceEdit && p != rbac.GradebookOversight {
			own.Permissions[p] = struct{}{}
		}
	}
	return own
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

// teacher is the actor's teaching day, sections and grading: each card only
// for an actor whose role grants what the card's own page needs.
func (s *Service) teacher(ctx context.Context, tx pgx.Tx, actor Actor, date, now time.Time) *TeacherSummary {
	inst := actor.InstitutionID
	own := ownClasses(actor)
	out := &TeacherSummary{}
	if actor.HasAny(rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit) {
		out.ActiveSession = card(ctx, tx, "active_session", func(tx pgx.Tx) (*attendance.ActiveSessionResponse, error) {
			return s.svc.Attendance.InTx(tx).GetActiveSession(ctx, inst, actor.UserID, now)
		})
		out.SectionsSummary = card(ctx, tx, "sections_summary", func(tx pgx.Tx) (*attendance.SectionsSummaryResponse, error) {
			return s.svc.Attendance.InTx(tx).ListSectionsSummary(ctx, own, date, nil, nil)
		})
	}
	if actor.HasAny(timetablePermissions...) {
		out.MyDayTimetable = card(ctx, tx, "my_day_timetable", func(tx pgx.Tx) (*timetable.DayTimetableResponse, error) {
			return s.svc.Timetable.InTx(tx).MyDayTimetable(ctx, actor, date, nil, now)
		})
	}
	if actor.HasAny(rbac.AcademicsGrades, rbac.GradebookOversight) {
		out.Assessments = card(ctx, tx, "assessments", func(tx pgx.Tx) (*TeacherAssessments, error) {
			return teacherAssessments(ctx, db.New(tx), actor)
		})
	}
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

// learner is one learner's attendance, results and day: the account's own
// student profile, or its ward. The learner is resolved once, from the
// account's links, and every card is about them; each card is read only for
// an actor whose role grants its self-service permission.
func (s *Service) learner(ctx context.Context, tx pgx.Tx, actor Actor, date time.Time, studentID *int64, now time.Time) (*LearnerSummary, error) {
	l, err := s.svc.Gradebook.InTx(tx).ResolveOwnLearner(ctx, actor, studentID)
	if err != nil {
		return nil, err
	}
	id := l.StudentID()
	var chosen *int64
	if len(l.Wards()) > 0 {
		// A guardian's: the other domains name the same child, and check
		// again that it is theirs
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

	if actor.Has(rbac.AttendanceSelf) {
		out.AttendanceSummary = card(ctx, tx, "attendance_summary", func(tx pgx.Tx) (*attendance.HistorySummary, error) {
			history, err := s.svc.Attendance.InTx(tx).MyHistory(ctx, actor, chosen, nil)
			if err != nil {
				return nil, err
			}
			return &history.Summary, nil
		})
	}
	if actor.Has(rbac.GradebookSelf) {
		report := card(ctx, tx, "report_card_summary", func(tx pgx.Tx) (*gradebook.StudentReportCardResponse, error) {
			return s.svc.Gradebook.InTx(tx).LearnerReportCard(ctx, actor, l)
		})
		if report != nil {
			out.ReportCard = learnerReportCard(report)
		}
		out.Performance = card(ctx, tx, "performance_summary", func(tx pgx.Tx) (*LearnerPerformance, error) {
			// Built on the report card above when it loaded
			analytics, err := s.svc.Gradebook.InTx(tx).LearnerAnalytics(ctx, actor, l, report)
			if err != nil {
				return nil, err
			}
			return learnerPerformance(analytics), nil
		})
		out.TestFeed = card(ctx, tx, "test_feed_summary", func(tx pgx.Tx) (*LearnerTestFeed, error) {
			feed, err := s.svc.Gradebook.InTx(tx).LearnerTestFeed(ctx, actor, l)
			if err != nil {
				return nil, err
			}
			return learnerTestFeed(feed), nil
		})
	}
	if actor.Has(rbac.AcademicsTimetableSelf) {
		out.MyDayTimetable = card(ctx, tx, "my_day_timetable", func(tx pgx.Tx) (*timetable.DayTimetableResponse, error) {
			day, err := s.svc.Timetable.InTx(tx).MyDayTimetable(ctx, actor, date, chosen, now)
			if err != nil {
				return nil, err
			}
			// The summary lists the children once, above
			day.Wards = nil
			return day, nil
		})
	}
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
