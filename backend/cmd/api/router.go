package main

import (
	"context"
	"log/slog"
	"net/http"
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
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/institution"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/scheduling"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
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
	// Writes sign-ins and refused requests to the audit trail in the
	// background; closed on shutdown, before the pool
	auditWriter *audit.AsyncWriter
}

func newApp(cfg config.Config, pool *pgxpool.Pool, logger *slog.Logger) *app {
	a := &app{cfg: cfg, pool: pool, logger: logger}
	a.authService = auth.NewService(pool, cfg.JWTSecret)
	a.roleService = role.NewService(pool)
	a.academicService = academic.NewService(pool)
	a.institutionService = institution.NewService(pool, a.roleService, a.academicService)
	a.studentService = student.NewService(pool)
	a.staffService = staff.NewService(pool)
	a.timetableService = timetable.NewService(pool)
	a.attendanceService = attendance.NewService(pool)
	a.gradebookService = gradebook.NewService(pool)
	a.syllabusService = syllabus.NewService(pool)
	a.auditService = audit.NewService(pool)
	a.announcementsService = announcements.NewService(pool)
	a.schedulingService = scheduling.NewService(pool)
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
// confirm or cancel bookings, so an alert commits with its change, and a
// rolled-back change leaves none.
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
	r.Use(middleware.Timeout(a.cfg.RequestTimeout))
	r.Use(middleware.Compress(5))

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
		// Tests, exams and events booked into classrooms and campus areas.
		// Without scheduling.manage, an account books only for the sections
		// and students it teaches, supervised by itself, and changes only its
		// own bookings; without scheduling.view or scheduling.manage, the
		// board holds it to its own (checked by the service)
		r.Route("/schedules", func(r chi.Router) {
			r.Use(requireAuth)
			// The account's own schedule: its classes', its wards', its duties
			r.With(anyOf(rbac.SchedulingSelf, rbac.SchedulingView, rbac.SchedulingBook, rbac.SchedulingManage)).
				Get("/my", schedulingHandler.MySchedule)
			browse := anyOf(rbac.SchedulingView, rbac.SchedulingBook, rbac.SchedulingManage)
			r.With(browse).Get("/venues", schedulingHandler.ListVenues)
			r.With(browse).Get("/venues/availability", schedulingHandler.Availability)
			r.Group(func(r chi.Router) {
				r.Use(perm(rbac.SchedulingManage))
				r.Post("/venues", schedulingHandler.CreateVenue)
				r.Put("/venues/{id}", schedulingHandler.UpdateVenue)
				r.Patch("/venues/{id}/status", schedulingHandler.SetVenueStatus)
			})
			r.With(browse).Get("/", schedulingHandler.List)
			r.Group(func(r chi.Router) {
				r.Use(anyOf(rbac.SchedulingBook, rbac.SchedulingManage))
				r.Get("/target-options", schedulingHandler.TargetOptions)
				r.Post("/check-conflicts", schedulingHandler.CheckConflicts)
				r.Post("/", schedulingHandler.Create)
				r.Put("/{id}", schedulingHandler.Update)
				r.Post("/{id}/cancel", schedulingHandler.Cancel)
				r.Patch("/{id}/status", schedulingHandler.SetStatus)
			})
			r.With(browse).Get("/{id}", schedulingHandler.Get)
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
