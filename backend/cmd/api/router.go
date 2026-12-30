package main

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/academic"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/announcements"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/attendance"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/config"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/dashboard"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/gradebook"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/homework"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/institution"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/scheduling"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staffattendance"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/storage"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/student"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/syllabus"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/timetable"
)

// Request budgets per client address for the unauthenticated endpoints.
const (
	loginLimit        = 10 // per minute
	registrationLimit = 5  // per hour
	directoryLimit    = 120
)

// Permission groups several routes share.
var (
	// The self-service permissions of learners and their guardians
	selfService = []rbac.Permission{
		rbac.AttendanceSelf, rbac.GradebookSelf, rbac.SyllabusSelf, rbac.AcademicsTimetableSelf,
	}
	// Whoever works with classes reads the academic structure
	academicsReaders = []rbac.Permission{
		rbac.AcademicsView, rbac.AcademicsManage, rbac.AcademicsCourses,
		rbac.AcademicsTimetable, rbac.AcademicsTimetableManage,
		rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit,
		rbac.AcademicsGrades, rbac.GradebookOversight,
		rbac.SyllabusView, rbac.SyllabusManage, rbac.SyllabusDeliver,
		rbac.StudentsView, rbac.StudentsEdit, rbac.StaffView, rbac.StaffEdit,
	}
	// The course catalog names the subjects of gradebooks, syllabi, timetables
	// and teaching assignments
	courseReaders = []rbac.Permission{
		rbac.AcademicsCourses, rbac.AcademicsView, rbac.AcademicsGrades, rbac.GradebookOversight,
		rbac.SyllabusView, rbac.SyllabusManage, rbac.SyllabusDeliver,
		rbac.AcademicsTimetable, rbac.AcademicsTimetableManage, rbac.StaffView, rbac.StaffEdit,
	}
)

// app holds the services and handlers the router serves.
type app struct {
	cfg    config.Config
	pool   *pgxpool.Pool
	logger *slog.Logger

	authService        *auth.Service
	roleService        *role.Service
	institutionService *institution.Service
	academicService    *academic.Service
	studentService     *student.Service
	staffService       *staff.Service
	timetableService   *timetable.Service
	attendanceService  *attendance.Service
	gradebookService   *gradebook.Service
	dashboardService   *dashboard.Service
	syllabusService    *syllabus.Service
	auditService       *audit.Service
	// Broadcasts, and the alerts gradebook, attendance and scheduling raise through it
	announcementsService *announcements.Service
	// Tests, exams and events booked into venues
	schedulingService *scheduling.Service
	// Homework, submissions and learning resources, their files in store
	homeworkService *homework.Service
	store           storage.Store
	// Staff attendance, leave and substitute cover
	staffAttendanceService *staffattendance.Service
	// Writes sign-ins and refused requests to the audit trail in the
	// background; closed on shutdown, before the pool
	auditWriter *audit.AsyncWriter
}

// appOption adjusts a new app.
type appOption func(*app)

// withStore keeps uploaded files in store.
func withStore(store storage.Store) appOption { return func(a *app) { a.store = store } }

// openStore is where uploaded files are kept: cfg.StorageDir, or in memory
// when none is set (tests). A directory that cannot be opened leaves a store
// that refuses every call, so uploads and downloads fail and the rest of the
// API still serves.
func openStore(cfg config.Config, logger *slog.Logger) storage.Store {
	if strings.TrimSpace(cfg.StorageDir) == "" {
		return storage.NewMemoryStore()
	}
	store, err := storage.NewLocalStore(cfg.StorageDir)
	if err != nil {
		logger.Error("file storage is unavailable", "dir", cfg.StorageDir, "error", err)
		return storage.Unavailable(err)
	}
	return store
}

func newApp(cfg config.Config, pool *pgxpool.Pool, logger *slog.Logger, opts ...appOption) *app {
	a := &app{cfg: cfg, pool: pool, logger: logger}
	for _, opt := range opts {
		opt(a)
	}
	if a.store == nil {
		a.store = openStore(cfg, logger)
	}
	a.authService = auth.NewService(pool, cfg.JWTSecret)
	a.roleService = role.NewService(pool)
	a.academicService = academic.NewService(pool)
	a.institutionService = institution.NewService(pool, a.roleService, a.academicService)
	a.staffAttendanceService = staffattendance.NewService(pool)
	// A new institution starts with the standard leave types
	a.institutionService.AddSeeder(a.staffAttendanceService)
	a.studentService = student.NewService(pool)
	a.staffService = staff.NewService(pool)
	a.timetableService = timetable.NewService(pool)
	a.attendanceService = attendance.NewService(pool)
	a.gradebookService = gradebook.NewService(pool)
	a.syllabusService = syllabus.NewService(pool)
	a.auditService = audit.NewService(pool)
	a.announcementsService = announcements.NewService(pool)
	a.schedulingService = scheduling.NewService(pool)
	a.homeworkService = homework.NewService(pool, a.store, homework.Limits{
		MaxUploadBytes:      cfg.MaxUploadBytes,
		MaxInstitutionBytes: cfg.MaxInstitutionStorageBytes,
	})
	a.wireNotifications()
	a.auditWriter = audit.NewAsyncWriter(pool, logger)
	// A role edit reaches every session of the role on its next request, and a
	// role change of an account signs it out at once
	a.roleService.SetOnRoleChanged(func(_ context.Context, roleID int32) { a.authService.InvalidateRole(roleID) })
	a.staffService.SetOnSessionsRevoked(a.authService.ForgetSession)
	// Leaving the institution (resigned staff, departed students) signs out at once too
	a.studentService.SetOnSessionsRevoked(a.authService.ForgetSession)
	a.dashboardService = dashboard.NewService(pool, dashboard.Services{
		Students:   a.studentService,
		Staff:      a.staffService,
		Attendance: a.attendanceService,
		Timetable:  a.timetableService,
		Gradebook:  a.gradebookService,
	})
	return a
}

// wireNotifications has gradebook, attendance and scheduling raise their
// alerts inside the transactions that release results, save registers and
// confirm, cancel or delete bookings, so an alert commits with its change,
// and a rolled-back change leaves none.
func (a *app) wireNotifications() {
	n := a.announcementsService
	a.gradebookService.SetOnResultsPublished(func(ctx context.Context, q *db.Queries, ev gradebook.ResultsReleased) error {
		return n.NotifyResultsPublished(ctx, q, announcements.ResultPublishedEvent{
			InstitutionID: ev.InstitutionID,
			AssessmentID:  ev.AssessmentID,
			Title:         ev.Title,
			CourseName:    ev.CourseName,
			GradeID:       ev.GradeID,
			SectionID:     ev.SectionID,
			ReleasedBy:    ev.By,
		})
	})
	a.gradebookService.SetOnResultsWithdrawn(func(ctx context.Context, q *db.Queries, ev gradebook.ResultsReleased) error {
		return n.WithdrawResultsPublished(ctx, q, ev.InstitutionID, ev.AssessmentID)
	})
	a.attendanceService.SetOnAttendanceSaved(func(ctx context.Context, q *db.Queries, reg attendance.SavedRegister) error {
		return n.SyncAttendanceAbsences(ctx, q, announcements.AttendanceSavedEvent{
			InstitutionID: reg.InstitutionID,
			SectionID:     reg.SectionID,
			SectionName:   reg.SectionName,
			Date:          reg.Date,
			MarkedBy:      reg.MarkedBy,
			StudentIDs:    reg.StudentIDs,
		})
	})
	a.schedulingService.SetOnSchedulePublished(func(ctx context.Context, q *db.Queries, sn scheduling.ScheduleNotice) error {
		return n.NotifyScheduleEvent(ctx, q, scheduleNotice(sn))
	})
	a.schedulingService.SetOnScheduleCancelled(func(ctx context.Context, q *db.Queries, sn scheduling.ScheduleNotice) error {
		return n.NotifyScheduleCancelled(ctx, q, scheduleNotice(sn))
	})
	a.schedulingService.SetOnScheduleDeleted(n.WithdrawScheduleEvent)
	a.homeworkService.SetOnAssignmentPublished(func(ctx context.Context, q *db.Queries, hn homework.AssignmentNotice) error {
		return n.NotifyHomeworkAssignment(ctx, q, announcements.HomeworkAssignmentNotice{
			InstitutionID: hn.InstitutionID, AssignmentID: hn.AssignmentID, AssignmentType: hn.AssignmentType,
			Title: hn.Title, CourseName: hn.CourseName, DueAt: hn.DueAt, UTCOffsetMinutes: hn.UTCOffsetMinutes,
			AudienceType: hn.AudienceType, Targets: homeworkTargets(hn.Targets), DueChanged: hn.DueChanged, SyncOnly: hn.SyncOnly, By: hn.By,
		})
	})
	a.homeworkService.SetOnAssignmentWithdrawn(n.WithdrawHomeworkAssignment)
	a.homeworkService.SetOnFeedback(func(ctx context.Context, q *db.Queries, fn homework.FeedbackNotice) error {
		return n.NotifyHomeworkFeedback(ctx, q, announcements.HomeworkFeedbackNotice{
			InstitutionID: fn.InstitutionID, AssignmentID: fn.AssignmentID, SubmissionID: fn.SubmissionID,
			StudentID: fn.StudentID, AssignmentTitle: fn.AssignmentTitle, CourseName: fn.CourseName,
			Returned: fn.Returned, Marks: fn.Marks, MaxMarks: fn.MaxMarks, By: fn.By,
		})
	})
	a.homeworkService.SetOnResourcePublished(func(ctx context.Context, q *db.Queries, rn homework.ResourceNotice) error {
		return n.NotifyLearningResource(ctx, q, announcements.LearningResourceNotice{
			InstitutionID: rn.InstitutionID, ResourceID: rn.ResourceID, ResourceType: rn.ResourceType,
			Title: rn.Title, CourseName: rn.CourseName, AudienceType: rn.AudienceType,
			Targets: homeworkTargets(rn.Targets), SyncOnly: rn.SyncOnly, By: rn.By,
		})
	})
	a.homeworkService.SetOnResourceWithdrawn(n.WithdrawLearningResource)
	sa := a.staffAttendanceService
	sa.SetOnLeaveSubmitted(func(ctx context.Context, q *db.Queries, ln staffattendance.LeaveNotice) error {
		return n.NotifyStaffLeaveSubmitted(ctx, q, announcements.StaffLeaveNotice{
			InstitutionID: ln.InstitutionID, LeaveID: ln.LeaveID, StaffName: ln.StaffName, LeaveTypeName: ln.LeaveTypeName,
			StartDate: ln.StartDate, EndDate: ln.EndDate, IsHalfDay: ln.IsHalfDay, HalfDaySession: ln.HalfDaySession,
			DaysCount: ln.DaysCount, Reason: ln.Reason, RecipientUserIDs: ln.RecipientUserIDs, By: ln.By,
		})
	})
	sa.SetOnLeaveDecided(func(ctx context.Context, q *db.Queries, dn staffattendance.LeaveDecisionNotice) error {
		return n.NotifyStaffLeaveDecision(ctx, q, announcements.StaffLeaveDecisionNotice{
			InstitutionID: dn.InstitutionID, LeaveID: dn.LeaveID, StaffUserID: dn.StaffUserID, LeaveTypeName: dn.LeaveTypeName,
			StartDate: dn.StartDate, EndDate: dn.EndDate, IsHalfDay: dn.IsHalfDay, HalfDaySession: dn.HalfDaySession,
			DaysCount: dn.DaysCount, Decision: dn.Decision, Note: dn.Note, By: dn.By,
		})
	})
	sa.SetOnSubstituteAssigned(func(ctx context.Context, q *db.Queries, cn staffattendance.CoverageNotice) error {
		return n.NotifyStaffSubstituteAssigned(ctx, q, announcements.StaffSubstituteNotice{
			InstitutionID: cn.InstitutionID, CoverageID: cn.CoverageID, SubstituteUserID: cn.SubstituteUserID, Date: cn.Date,
			PeriodName: cn.PeriodName, StartTime: cn.StartTime, EndTime: cn.EndTime, SectionName: cn.SectionName,
			CourseName: cn.CourseName, RoomNumber: cn.RoomNumber, AbsentName: cn.AbsentName, Reassigned: cn.Reassigned, By: cn.By,
		})
	})
	sa.SetOnAlertWithdrawn(func(ctx context.Context, q *db.Queries, inst int32, refs ...staffattendance.AlertRef) error {
		out := make([]announcements.StaffAlertRef, len(refs))
		for i, r := range refs {
			out[i] = announcements.StaffAlertRef{Kind: r.Kind, ID: r.ID}
		}
		return n.WithdrawStaffAttendanceAlert(ctx, q, inst, out...)
	})
}

// homeworkTargets is homework's selectors as announcements addresses them.
func homeworkTargets(in []homework.TargetRef) []announcements.TargetRef {
	out := make([]announcements.TargetRef, len(in))
	for i, t := range in {
		out[i] = announcements.TargetRef{Type: t.Type, ID: t.ID}
	}
	return out
}

// fileTransfer reports whether a request moves a file: an upload, or a
// download. Those run under FileTransferTimeout rather than RequestTimeout,
// and are sent uncompressed (with their Content-Length).
func fileTransfer(r *http.Request) bool {
	const files = "/api/v1/homework/files"
	p := r.URL.Path
	return p == files || p == files+"/" || strings.HasPrefix(p, files+"/") && strings.HasSuffix(p, "/download")
}

// byRoute is normal for every request but a file transfer, which gets transfer.
func byRoute(normal, transfer func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		n, t := normal(next), transfer(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if fileTransfer(r) {
				t.ServeHTTP(w, r)
				return
			}
			n.ServeHTTP(w, r)
		})
	}
}

// transferTimeout is how long a file transfer may take.
func (a *app) transferTimeout() time.Duration {
	if a.cfg.FileTransferTimeout > a.cfg.RequestTimeout {
		return a.cfg.FileTransferTimeout
	}
	return a.cfg.RequestTimeout
}

// scheduleNotice is a booking's notice as announcements words it.
func scheduleNotice(sn scheduling.ScheduleNotice) announcements.ScheduleEventNotice {
	targets := make([]announcements.TargetRef, len(sn.Targets))
	for i, t := range sn.Targets {
		targets[i] = announcements.TargetRef{Type: t.Type, ID: t.ID}
	}
	return announcements.ScheduleEventNotice{
		InstitutionID:    sn.InstitutionID,
		EventID:          sn.EventID,
		EventType:        sn.EventType,
		Title:            sn.Title,
		VenueName:        sn.VenueName,
		VenueBuilding:    sn.VenueBuilding,
		VenueFloor:       sn.VenueFloor,
		StartsAt:         sn.StartsAt,
		EndsAt:           sn.EndsAt,
		UTCOffsetMinutes: sn.UTCOffsetMinutes,
		CourseName:       sn.CourseName,
		SupervisorName:   sn.SupervisorName,
		AudienceType:     sn.AudienceType,
		RecipientGroup:   sn.RecipientGroup,
		Targets:          targets,
		ScheduleChanged:  sn.Rescheduled,
		Reason:           sn.Reason,
		By:               sn.By,
	}
}

func (a *app) router() http.Handler {
	authHandler := auth.NewHandler(a.authService, auth.WithAuditWriter(a.auditWriter))
	roleHandler := role.NewHandler(a.roleService)
	institutionHandler := institution.NewHandler(a.institutionService, institution.Options{
		AllowSelfRegistration: a.cfg.AllowSelfRegistration,
		PlatformAdminSecret:   a.cfg.PlatformAdminSecret,
	})
	academicHandler := academic.NewHandler(a.academicService)
	studentHandler := student.NewHandler(a.studentService)
	staffHandler := staff.NewHandler(a.staffService)
	timetableHandler := timetable.NewHandler(a.timetableService)
	attendanceHandler := attendance.NewHandler(a.attendanceService)
	gradebookHandler := gradebook.NewHandler(a.gradebookService)
	dashboardHandler := dashboard.NewHandler(a.dashboardService)
	syllabusHandler := syllabus.NewHandler(a.syllabusService)
	auditHandler := audit.NewHandler(a.auditService)
	announcementsHandler := announcements.NewHandler(a.announcementsService)
	schedulingHandler := scheduling.NewHandler(a.schedulingService)
	eventsHandler := schedulingHandler.ForDomain(scheduling.DomainEvents)
	examsHandler := schedulingHandler.ForDomain(scheduling.DomainExams)
	homeworkHandler := homework.NewHandler(a.homeworkService, a.transferTimeout())
	staffAttendanceHandler := staffattendance.NewHandler(a.staffAttendanceService)

	requireAuth := auth.AuthMiddleware(a.cfg.JWTSecret, auth.WithSessionValidator(a.authService))
	// Every protected route declares the permissions it needs (see routePolicies
	// in router_test.go, which fails for a route that declares none). Every
	// request a policy refuses is recorded in the audit trail.
	policies := httpx.WithPolicyAuditor(a.auditWriter)
	perm := policies.RequirePermission
	anyOf := policies.RequireAnyPermission
	clientIP := func(r *http.Request) string { return httpx.ClientIP(r, a.cfg.TrustProxy) }
	limit := func(n int, window time.Duration) func(http.Handler) http.Handler {
		return httpx.NewRateLimiter(n, window).Middleware(clientIP)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	// The request id, address and user agent every audit event carries
	r.Use(audit.RequestContext(clientIP))
	r.Use(httpx.RequestLogger(a.logger))
	r.Use(middleware.Recoverer)
	r.Use(httpx.SecurityHeaders(a.cfg.IsProduction()))
	r.Use(httpx.CORS(a.cfg.AllowedOrigins, !a.cfg.IsProduction()))
	// File transfers get longer, and are sent as they are
	r.Use(byRoute(middleware.Timeout(a.cfg.RequestTimeout), middleware.Timeout(a.transferTimeout())))
	r.Use(byRoute(middleware.Compress(5), func(next http.Handler) http.Handler { return next }))

	// Liveness: the process is up
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "time": time.Now().Format(time.RFC3339)})
	})
	// Readiness: the database answers
	r.Get("/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := a.pool.Ping(ctx); err != nil {
			a.logger.WarnContext(ctx, "readiness check failed", "error", err)
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "database": "unreachable"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready", "database": "ok"})
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Route("/auth", func(r chi.Router) {
			r.With(limit(loginLimit, time.Minute)).Post("/login", authHandler.Login)
			r.With(requireAuth).Get("/me", authHandler.Me)
		})

		// Public: the sign-in screen's directory search, the remembered
		// institution and self-service onboarding. Nothing of an
		// institution's roles is public.
		r.Route("/institutions", func(r chi.Router) {
			directory := limit(directoryLimit, time.Minute)
			r.With(directory).Get("/", institutionHandler.List)
			r.With(directory).Get("/{id}", institutionHandler.GetByID)
			r.With(limit(registrationLimit, time.Hour)).Post("/", institutionHandler.Register)
		})

		r.Route("/departments", func(r chi.Router) {
			r.Use(requireAuth)
			// Role, staff and course editors all pick departments
			r.With(anyOf(rbac.SystemRoles, rbac.StaffView, rbac.StaffEdit, rbac.AcademicsCourses)).Get("/", roleHandler.ListDepartments)
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.SystemRoles))
				r.Post("/", roleHandler.CreateDepartment)
				r.Put("/{name}", roleHandler.RenameDepartment)
				r.Delete("/{name}", roleHandler.DeleteDepartment)
			})
		})
		// The catalog of permissions there are: any signed-in account may know it
		r.Route("/permissions", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/", roleHandler.ListPermissions)
		})
		r.Route("/institutional-roles", func(r chi.Router) {
			r.Use(requireAuth)
			// Staff editors list roles to pick one for a staff member
			r.With(anyOf(rbac.SystemRoles, rbac.StaffEdit)).Get("/", roleHandler.ListRoles)
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.SystemRoles))
				r.Post("/", roleHandler.CreateRole)
				r.Put("/{id}", roleHandler.UpdateRole)
				r.Delete("/{id}", roleHandler.DeleteRole)
			})
		})

		r.Route("/academics", func(r chi.Router) {
			r.Use(requireAuth)
			// The academic structure every module's pickers are built on
			readers := anyOf(academicsReaders...)
			r.With(readers).Get("/overview", academicHandler.Overview)
			// Terms name the term of a learner's own results and timetable too
			r.With(anyOf(append(academicsReaders, selfService...)...)).Get("/terms", academicHandler.ListTerms)
			r.With(readers).Get("/grades", academicHandler.ListGrades)
			r.With(readers).Get("/sections", academicHandler.ListSections)
			r.With(readers).Get("/teachers", academicHandler.ListTeachers)
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.AcademicsManage))
				r.Post("/terms", academicHandler.CreateTerm)
				r.Post("/terms/{id}/set-current", academicHandler.SetCurrentTerm)
				r.Post("/grades", academicHandler.CreateGrade)
				r.Post("/sections", academicHandler.CreateSection)
				r.Put("/grades/{id}", academicHandler.UpdateGrade)
				r.Delete("/grades/{id}", academicHandler.DeleteGrade)
				r.Put("/sections/{id}", academicHandler.UpdateSection)
				r.Delete("/sections/{id}", academicHandler.DeleteSection)
			})
		})
		r.Route("/students", func(r chi.Router) {
			r.Use(requireAuth)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.StudentsView, rbac.StudentsEdit))
				r.Get("/", studentHandler.List)
				r.Get("/stats", studentHandler.Stats)
				r.Get("/{id}", studentHandler.Get)
			})
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.StudentsEdit))
				r.Post("/enroll", studentHandler.Enroll)
				r.Put("/{id}", studentHandler.Update)
			})
			r.With(perm(rbac.StudentsGuardians)).Post("/{id}/guardians", studentHandler.LinkGuardian)
		})
		r.Route("/staff", func(r chi.Router) {
			r.Use(requireAuth)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.StaffView, rbac.StaffEdit))
				r.Get("/", staffHandler.List)
				r.Get("/stats", staffHandler.Stats)
				r.Get("/{id}", staffHandler.Get)
				r.Get("/{id}/courses", staffHandler.ListCourses)
			})
			// Which roles may be handed out is checked by the service (rbac.MayAssign)
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.StaffEdit))
				r.Post("/", staffHandler.Create)
				r.Put("/{id}", staffHandler.Update)
			})
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.AcademicsCourses))
				r.Post("/{id}/courses", staffHandler.AssignCourse)
				r.Delete("/courses/{assignment_id}", staffHandler.RemoveCourse)
			})
		})
		r.Route("/courses", func(r chi.Router) {
			r.Use(requireAuth)
			r.With(anyOf(courseReaders...)).Get("/", staffHandler.ListCatalog)
			r.With(perm(rbac.AcademicsCourses)).Post("/", staffHandler.CreateCatalogCourse)
		})
		r.Route("/timetable", func(r chi.Router) {
			r.Use(requireAuth)
			// The account's own week and day, resolved from what it teaches or is linked to
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.AcademicsTimetableSelf, rbac.AcademicsTimetable, rbac.AcademicsTimetableManage))
				r.Get("/my", timetableHandler.MyTimetable)
				r.Get("/my/day", timetableHandler.MyDayTimetable)
			})
			// The bell schedule: timetables and attendance registers are laid out on it
			r.With(anyOf(rbac.AcademicsTimetable, rbac.AcademicsTimetableManage, rbac.AcademicsTimetableSelf,
				rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit)).Get("/periods", timetableHandler.ListPeriods)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.AcademicsTimetable, rbac.AcademicsTimetableManage))
				r.Get("/day", timetableHandler.DayTimetable)
				r.Get("/section/{section_id}", timetableHandler.SectionTimetable)
				r.Get("/teacher/{teacher_id}", timetableHandler.TeacherTimetable)
			})
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.AcademicsTimetableManage))
				r.Post("/periods", timetableHandler.CreatePeriod)
				r.Put("/periods/{id}", timetableHandler.UpdatePeriod)
				r.Delete("/periods/{id}", timetableHandler.DeletePeriod)
				r.Post("/check-conflict", timetableHandler.CheckConflict)
				r.Post("/slots", timetableHandler.CreateSlot)
				r.Put("/slots/{id}", timetableHandler.UpdateSlot)
				r.Delete("/slots/{id}", timetableHandler.DeleteSlot)
			})
		})
		// Without attendance.edit, every attendance read and write is held to the
		// sections the account is assigned to (checked by the service)
		r.Route("/attendance", func(r chi.Router) {
			r.Use(requireAuth)
			r.With(anyOf(rbac.AttendanceSelf, rbac.AttendanceView, rbac.AttendanceEdit)).Get("/my", attendanceHandler.MyHistory)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit))
				r.Get("/roster", attendanceHandler.GetRoster)
				r.Get("/active-session", attendanceHandler.GetActiveSession)
				r.Get("/sections", attendanceHandler.ListSectionsSummary)
				r.Get("/stats", attendanceHandler.GetStats)
			})
			r.With(anyOf(rbac.AttendanceMark, rbac.AttendanceEdit)).Post("/batch", attendanceHandler.SaveBatch)
			r.With(perm(rbac.AttendanceEdit)).Get("/at-risk", attendanceHandler.ListAtRisk)
		})
		// Every card of the signed-in account's dashboard, in one request and
		// one transaction: whichever cards its permissions open
		r.Route("/dashboard", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/summary", dashboardHandler.Summary)
		})
		// Without gradebook.oversight, assessments and results are held to the
		// courses and sections the account teaches (checked by the service)
		r.Route("/gradebook", func(r chi.Router) {
			r.Use(requireAuth)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.GradebookSelf, rbac.AcademicsGrades, rbac.GradebookOversight))
				r.Get("/report-card", gradebookHandler.GetReportCard)
				r.Get("/performance", gradebookHandler.GetPerformance)
				r.Get("/test-feed", gradebookHandler.GetStudentTestFeed)
			})
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.GradebookOversight))
				r.Get("/institutional-overview", gradebookHandler.GetInstitutionalReportCard)
				r.Get("/institutional-analytics", gradebookHandler.GetInstitutionalAnalytics)
			})
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.AcademicsGrades, rbac.GradebookOversight))
				r.Get("/classes", gradebookHandler.ListClasses)
				r.Get("/assessments", gradebookHandler.ListAssessments)
				r.Post("/assessments", gradebookHandler.CreateAssessment)
				r.Put("/assessments/{id}", gradebookHandler.UpdateAssessment)
				r.Patch("/assessments/{id}/status", gradebookHandler.UpdateAssessmentStatus)
				r.Delete("/assessments/{id}", gradebookHandler.DeleteAssessment)
				r.Get("/assessments/{id}/roster", gradebookHandler.GetGradebookRoster)
				r.Post("/assessments/marks", gradebookHandler.SaveMarks)
			})
		})
		// Curriculum blueprints, defined once per (term, grade, course), and each
		// section's progress through them
		r.Route("/syllabus", func(r chi.Router) {
			r.Use(requireAuth)
			// The account's own (or its ward's), resolved from its links
			r.With(perm(rbac.SyllabusSelf)).Get("/learner", syllabusHandler.GetLearnerSyllabus)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.SyllabusView, rbac.SyllabusManage))
				r.Get("/curriculum", syllabusHandler.GetCurriculum)
				r.Get("/oversight", syllabusHandler.GetOversight)
			})
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.SyllabusManage))
				r.Post("/copy", syllabusHandler.CopyCurriculum)
				r.Post("/units", syllabusHandler.CreateUnit)
				r.Put("/units/reorder", syllabusHandler.ReorderUnits)
				r.Put("/units/{id}", syllabusHandler.UpdateUnit)
				r.Delete("/units/{id}", syllabusHandler.DeleteUnit)
				r.Post("/topics", syllabusHandler.CreateTopic)
				r.Put("/topics/reorder", syllabusHandler.ReorderTopics)
				r.Put("/topics/{id}", syllabusHandler.UpdateTopic)
				r.Delete("/topics/{id}", syllabusHandler.DeleteTopic)
			})
			// Oversight sees any section's checklist; delivery only those of
			// courses the account teaches (checked by the service)
			r.With(anyOf(rbac.SyllabusView, rbac.SyllabusManage, rbac.SyllabusDeliver)).
				Get("/sections/{section_id}/courses/{course_id}", syllabusHandler.GetSectionCourseSyllabus)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.SyllabusDeliver, rbac.SyllabusManage))
				r.Get("/teaching", syllabusHandler.ListTeachingClasses)
				r.Put("/sections/{section_id}/topics/{topic_id}/progress", syllabusHandler.SetTopicProgress)
				r.Put("/sections/{section_id}/units/{unit_id}/progress", syllabusHandler.SetUnitProgress)
			})
		})
		// The signed-in account's own feed and bell: whatever is addressed to
		// it. Senders and managers have one too.
		r.Route("/notifications", func(r chi.Router) {
			r.Use(requireAuth)
			r.Use(anyOf(rbac.AnnouncementsRead, rbac.AnnouncementsSend, rbac.AnnouncementsManage))
			r.Get("/", announcementsHandler.ListMyNotifications)
			r.Get("/unread-count", announcementsHandler.UnreadCount)
			r.Post("/read-all", announcementsHandler.MarkAllRead)
			r.Post("/{id}/read", announcementsHandler.MarkRead)
			r.Post("/{id}/unread", announcementsHandler.MarkUnread)
		})
		// The broadcast studio. Without announcements.manage, an account
		// writes only to the sections and students it teaches, and changes
		// only its own broadcasts (checked by the service)
		r.Route("/announcements", func(r chi.Router) {
			r.Use(requireAuth)
			r.Use(anyOf(rbac.AnnouncementsSend, rbac.AnnouncementsManage))
			r.Get("/", announcementsHandler.ListBroadcasts)
			r.Get("/targets", announcementsHandler.ListTargetOptions)
			r.Get("/{id}", announcementsHandler.GetBroadcast)
			r.Post("/", announcementsHandler.CreateBroadcast)
			r.Put("/{id}", announcementsHandler.UpdateBroadcast)
			r.Post("/{id}/archive", announcementsHandler.ArchiveBroadcast)
		})
		// Campus events, and the classrooms, halls and areas every booking
		// (event or exam) is made in. Without scheduling.manage, an account
		// books events only for the sections and students it teaches,
		// supervised by itself, and changes only its own; without
		// scheduling.view or scheduling.manage, the board holds it to its own
		// (checked by the service). Tests and exams are not reachable here.
		r.Route("/schedules", func(r chi.Router) {
			r.Use(requireAuth)
			// The account's own events: its classes', its wards', its duties
			r.With(anyOf(rbac.SchedulingSelf, rbac.SchedulingView, rbac.SchedulingBook, rbac.SchedulingManage)).
				Get("/my", eventsHandler.MySchedule)
			browse := anyOf(rbac.SchedulingView, rbac.SchedulingBook, rbac.SchedulingManage)
			r.With(browse).Get("/venues", eventsHandler.ListVenues)
			r.With(browse).Get("/venues/availability", eventsHandler.Availability)
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.SchedulingManage))
				r.Post("/venues", schedulingHandler.CreateVenue)
				r.Put("/venues/{id}", schedulingHandler.UpdateVenue)
				r.Patch("/venues/{id}/status", schedulingHandler.SetVenueStatus)
			})
			r.With(browse).Get("/", eventsHandler.List)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.SchedulingBook, rbac.SchedulingManage))
				r.Get("/target-options", eventsHandler.TargetOptions)
				r.Post("/check-conflicts", eventsHandler.CheckConflicts)
				r.Post("/", eventsHandler.Create)
				r.Put("/{id}", eventsHandler.Update)
				r.Post("/{id}/cancel", eventsHandler.Cancel)
				r.Patch("/{id}/status", eventsHandler.SetStatus)
				r.Delete("/{id}", eventsHandler.Delete)
			})
			r.With(browse).Get("/{id}", eventsHandler.Get)
		})
		// Tests and examinations, booked into the same venues as events (an
		// exam and an event never hold one room at once). Learners and
		// guardians (exams.self) reach only their own exams and the summary;
		// the board, venues, availability and every write need exams.view,
		// exams.book or exams.manage. Without exams.manage, an account books
		// only for what it teaches and changes or deletes only its own
		// (checked by the service). Events are not reachable here.
		r.Route("/exams", func(r chi.Router) {
			r.Use(requireAuth)
			own := anyOf(rbac.ExamsSelf, rbac.ExamsView, rbac.ExamsBook, rbac.ExamsManage)
			browse := anyOf(rbac.ExamsView, rbac.ExamsBook, rbac.ExamsManage)
			r.With(own).Get("/my", examsHandler.MySchedule)
			r.With(own).Get("/summary", examsHandler.ExamSummary)
			// The venue picker and hall availability, read-only: venues are
			// managed under /schedules (scheduling.manage)
			r.With(browse).Get("/venues", examsHandler.ListVenues)
			r.With(browse).Get("/venues/availability", examsHandler.Availability)
			r.With(browse).Get("/", examsHandler.List)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.ExamsBook, rbac.ExamsManage))
				r.Get("/target-options", examsHandler.TargetOptions)
				r.Post("/check-conflicts", examsHandler.CheckConflicts)
				r.Post("/", examsHandler.Create)
				r.Put("/{id}", examsHandler.Update)
				r.Post("/{id}/cancel", examsHandler.Cancel)
				r.Patch("/{id}/status", examsHandler.SetStatus)
				r.Delete("/{id}", examsHandler.Delete)
			})
			// One exam: its learners' and guardians' too, when it is theirs
			r.With(own).Get("/{id}", examsHandler.Get)
		})
		// Homework, the work learners hand in, and learning resources.
		// Learners and guardians (homework.self) read their own (a
		// guardian, a ward's); only homework.submit hands work in, and only
		// an enrolled learner's own. The board and library need
		// homework.view, teach or manage; setting homework, sharing
		// resources and grading need homework.teach (the sections and
		// students the account teaches, its own assignments) or
		// homework.manage. Files are downloaded by what they are attached
		// to (checked by the service): ids reveal nothing.
		r.Route("/homework", func(r chi.Router) {
			r.Use(requireAuth)
			own := anyOf(rbac.HomeworkSelf, rbac.HomeworkSubmit, rbac.HomeworkView, rbac.HomeworkTeach, rbac.HomeworkManage)
			browse := anyOf(rbac.HomeworkView, rbac.HomeworkTeach, rbac.HomeworkManage)
			teach := anyOf(rbac.HomeworkTeach, rbac.HomeworkManage)
			r.With(own).Get("/summary", homeworkHandler.Summary)
			r.With(own).Get("/my", homeworkHandler.My)
			r.With(own).Get("/resources/my", homeworkHandler.MyResources)
			r.With(own).Get("/files/{id}/download", homeworkHandler.Download)
			r.With(anyOf(rbac.HomeworkSubmit, rbac.HomeworkTeach, rbac.HomeworkManage)).Post("/files", homeworkHandler.Upload)
			r.With(browse).Get("/", homeworkHandler.List)
			r.With(browse).Get("/resources", homeworkHandler.ListResources)
			r.With(perm(rbac.HomeworkSubmit)).Put("/{id}/submission", homeworkHandler.SaveSubmission)
			r.Group(func(r chi.Router) {
				r.Use(teach)
				r.Get("/options", homeworkHandler.Options)
				r.Post("/", homeworkHandler.Create)
				r.Put("/{id}", homeworkHandler.Update)
				r.Patch("/{id}/status", homeworkHandler.SetStatus)
				r.Delete("/{id}", homeworkHandler.Delete)
				r.Get("/{id}/submissions", homeworkHandler.Submissions)
				r.Get("/{id}/submissions/{submission_id}", homeworkHandler.Submission)
				r.Post("/{id}/submissions/{submission_id}/grade", homeworkHandler.Grade)
				r.Post("/resources", homeworkHandler.CreateResource)
				r.Put("/resources/{id}", homeworkHandler.UpdateResource)
				r.Patch("/resources/{id}/status", homeworkHandler.SetResourceStatus)
				r.Delete("/resources/{id}", homeworkHandler.DeleteResource)
			})
			r.With(own).Get("/resources/{id}", homeworkHandler.GetResource)
			r.With(own).Get("/{id}", homeworkHandler.Get)
		})
		// Staff attendance, leave and substitute cover. A member of staff
		// (staff_attendance.self) checks in and out, applies for and cancels
		// their own leave, and reads their duties; the register, leave queue
		// and cover need staff_attendance.view, mark or manage; marking and
		// assigning cover need mark or manage; deciding leave, the policy and
		// leave types need manage; reports need export. The institution is
		// always the token's: a query naming one is refused.
		r.Route("/staff-attendance", func(r chi.Router) {
			r.Use(requireAuth)
			r.Use(staffattendance.RejectInstitutionParam)
			own := anyOf(rbac.StaffAttendanceSelf, rbac.StaffAttendanceView, rbac.StaffAttendanceMark,
				rbac.StaffAttendanceManage, rbac.StaffAttendanceExport)
			self := perm(rbac.StaffAttendanceSelf)
			browse := anyOf(rbac.StaffAttendanceView, rbac.StaffAttendanceMark, rbac.StaffAttendanceManage)
			marker := anyOf(rbac.StaffAttendanceMark, rbac.StaffAttendanceManage)
			manager := perm(rbac.StaffAttendanceManage)
			r.With(own).Get("/summary", staffAttendanceHandler.Summary)
			r.With(own).Get("/policy", staffAttendanceHandler.GetPolicy)
			r.With(own).Get("/leave-types", staffAttendanceHandler.LeaveTypes)
			r.With(self).Get("/self", staffAttendanceHandler.Self)
			r.With(self).Post("/self/check-in", staffAttendanceHandler.CheckIn)
			r.With(self).Post("/self/check-out", staffAttendanceHandler.CheckOut)
			r.With(self).Get("/leaves/my", staffAttendanceHandler.MyLeave)
			r.With(self).Get("/leaves/balances", staffAttendanceHandler.Balances)
			r.With(self).Post("/leaves", staffAttendanceHandler.ApplyLeave)
			r.With(anyOf(rbac.StaffAttendanceSelf, rbac.StaffAttendanceManage)).Post("/leaves/{id}/cancel", staffAttendanceHandler.CancelLeave)
			r.With(self).Get("/coverages/my", staffAttendanceHandler.MyCoverages)
			r.With(browse).Get("/register", staffAttendanceHandler.Register)
			r.With(browse).Get("/leaves", staffAttendanceHandler.ListLeave)
			r.With(browse).Get("/coverages", staffAttendanceHandler.Coverages)
			r.With(marker).Get("/coverages/candidates", staffAttendanceHandler.Candidates)
			r.With(marker).Post("/register/batch", staffAttendanceHandler.SaveRegister)
			r.With(marker).Post("/coverages", staffAttendanceHandler.AssignSubstitute)
			r.With(marker).Patch("/coverages/{id}/status", staffAttendanceHandler.SetCoverageStatus)
			r.With(perm(rbac.StaffAttendanceExport)).Get("/export", staffAttendanceHandler.Export)
			r.With(manager).Put("/policy", staffAttendanceHandler.UpdatePolicy)
			r.With(manager).Post("/leave-types", staffAttendanceHandler.CreateLeaveType)
			r.With(manager).Put("/leave-types/{id}", staffAttendanceHandler.UpdateLeaveType)
			r.With(manager).Post("/leaves/{id}/approve", staffAttendanceHandler.ApproveLeave)
			r.With(manager).Post("/leaves/{id}/reject", staffAttendanceHandler.RejectLeave)
			// One leave: one's own, or anyone's with view, mark or manage (the service decides)
			r.With(own).Get("/leaves/{id}", staffAttendanceHandler.GetLeave)
		})
		// The institution's audit trail: who did what, and every refused request
		r.Route("/audit-logs", func(r chi.Router) {
			r.Use(requireAuth)
			r.Use(perm(rbac.SystemAudit))
			r.Get("/", auditHandler.List)
			r.Get("/stats", auditHandler.Stats)
			r.Get("/export", auditHandler.ExportCSV)
		})
	})
	return r
}
