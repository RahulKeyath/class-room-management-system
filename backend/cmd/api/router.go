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
	"github.com/RahulKeyath/class-room-management-system/backend/internal/attendance"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/config"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/dashboard"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/gradebook"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/institution"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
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
	publicRolesLimit  = 60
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
	a.dashboardService = dashboard.NewService(pool, dashboard.Services{
		Students:   a.studentService,
		Staff:      a.staffService,
		Attendance: a.attendanceService,
		Timetable:  a.timetableService,
		Gradebook:  a.gradebookService,
	})
	return a
}

func (a *app) router() http.Handler {
	authHandler := auth.NewHandler(a.authService)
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

	requireAuth := auth.AuthMiddleware(a.cfg.JWTSecret, auth.WithSessionValidator(a.authService))
	requireAdmin := httpx.RequireRole("admin")
	clientIP := func(r *http.Request) string { return httpx.ClientIP(r, a.cfg.TrustProxy) }
	limit := func(n int, window time.Duration) func(http.Handler) http.Handler {
		return httpx.NewRateLimiter(n, window).Middleware(clientIP)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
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

		// Public: the sign-in screen's directory, role picker and self-service onboarding
		r.Route("/institutions", func(r chi.Router) {
			r.With(limit(directoryLimit, time.Minute)).Get("/", institutionHandler.List)
			r.With(limit(registrationLimit, time.Hour)).Post("/", institutionHandler.Register)
			r.With(limit(publicRolesLimit, time.Minute)).Get("/{id}/public-roles", roleHandler.ListPublicRoles)
		})

		r.Route("/departments", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/", roleHandler.ListDepartments)
			r.Group(func(r chi.Router) {
				r.Use(requireAdmin)
				r.Post("/", roleHandler.CreateDepartment)
				r.Put("/{name}", roleHandler.RenameDepartment)
				r.Delete("/{name}", roleHandler.DeleteDepartment)
			})
		})
		r.Route("/permissions", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/", roleHandler.ListPermissions)
		})
		r.Route("/institutional-roles", func(r chi.Router) {
			r.Use(requireAuth)
			r.With(httpx.RequireRole("admin", "staff")).Get("/", roleHandler.ListRoles)
			r.Group(func(r chi.Router) {
				r.Use(requireAdmin)
				r.Post("/", roleHandler.CreateRole)
				r.Put("/{id}", roleHandler.UpdateRole)
				r.Delete("/{id}", roleHandler.DeleteRole)
			})
		})

		r.Route("/academics", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/overview", academicHandler.Overview)
			r.Get("/terms", academicHandler.ListTerms)
			r.Get("/grades", academicHandler.ListGrades)
			r.Get("/sections", academicHandler.ListSections)
			r.Get("/teachers", academicHandler.ListTeachers)
			r.Group(func(r chi.Router) {
				r.Use(academic.RequireAdmin)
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
				r.Use(student.RequireRole("admin", "staff", "teacher"))
				r.Get("/", studentHandler.List)
				r.Get("/stats", studentHandler.Stats)
				r.Get("/{id}", studentHandler.Get)
			})
			r.Group(func(r chi.Router) {
				r.Use(student.RequireRole("admin", "staff"))
				r.Post("/enroll", studentHandler.Enroll)
				r.Put("/{id}", studentHandler.Update)
				r.Post("/{id}/guardians", studentHandler.LinkGuardian)
			})
		})
		r.Route("/staff", func(r chi.Router) {
			r.Use(requireAuth)
			r.Group(func(r chi.Router) {
				r.Use(staff.RequireRole("admin", "staff"))
				r.Get("/", staffHandler.List)
				r.Get("/stats", staffHandler.Stats)
				r.Get("/{id}", staffHandler.Get)
				r.Get("/{id}/courses", staffHandler.ListCourses)
				r.Post("/", staffHandler.Create)
				r.Put("/{id}", staffHandler.Update)
			})
			r.Group(func(r chi.Router) {
				r.Use(staff.RequireRole("admin"))
				r.Post("/{id}/courses", staffHandler.AssignCourse)
				r.Delete("/courses/{assignment_id}", staffHandler.RemoveCourse)
			})
		})
		r.Route("/courses", func(r chi.Router) {
			r.Use(requireAuth)
			r.With(staff.RequireRole("admin", "staff", "teacher")).Get("/", staffHandler.ListCatalog)
			r.With(staff.RequireRole("admin")).Post("/", staffHandler.CreateCatalogCourse)
		})
		r.Route("/timetable", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/periods", timetableHandler.ListPeriods)
			r.Get("/my", timetableHandler.MyTimetable)
			r.Get("/my/day", timetableHandler.MyDayTimetable)
			r.Group(func(r chi.Router) {
				r.Use(timetable.RequireRole("admin"))
				r.Post("/periods", timetableHandler.CreatePeriod)
				r.Put("/periods/{id}", timetableHandler.UpdatePeriod)
				r.Delete("/periods/{id}", timetableHandler.DeletePeriod)
			})
			r.Group(func(r chi.Router) {
				r.Use(timetable.RequireRole("admin", "staff", "teacher"))
				r.Get("/day", timetableHandler.DayTimetable)
				r.Get("/section/{section_id}", timetableHandler.SectionTimetable)
				r.Get("/teacher/{teacher_id}", timetableHandler.TeacherTimetable)
			})
			r.Group(func(r chi.Router) {
				r.Use(timetable.RequireRole("admin", "staff"))
				r.Post("/check-conflict", timetableHandler.CheckConflict)
				r.Post("/slots", timetableHandler.CreateSlot)
				r.Put("/slots/{id}", timetableHandler.UpdateSlot)
				r.Delete("/slots/{id}", timetableHandler.DeleteSlot)
			})
		})
		r.Route("/attendance", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/my", attendanceHandler.MyHistory)
			r.Group(func(r chi.Router) {
				r.Use(attendance.RequireRole("admin", "staff", "teacher"))
				r.Get("/roster", attendanceHandler.GetRoster)
				r.Post("/batch", attendanceHandler.SaveBatch)
				r.Get("/active-session", attendanceHandler.GetActiveSession)
				r.Get("/sections", attendanceHandler.ListSectionsSummary)
				r.Get("/stats", attendanceHandler.GetStats)
			})
			r.Group(func(r chi.Router) {
				r.Use(attendance.RequireRole("admin", "staff"))
				r.Get("/at-risk", attendanceHandler.ListAtRisk)
			})
		})
		// Every card of the signed-in account's dashboard, in one request and
		// one transaction; the response says which portal it is for
		r.Route("/dashboard", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/summary", dashboardHandler.Summary)
		})
		r.Route("/gradebook", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/report-card", gradebookHandler.GetReportCard)
			r.Get("/performance", gradebookHandler.GetPerformance)
			r.Get("/test-feed", gradebookHandler.GetStudentTestFeed)
			r.Group(func(r chi.Router) {
				r.Use(gradebook.RequireRole("admin", "staff"))
				r.Get("/institutional-overview", gradebookHandler.GetInstitutionalReportCard)
				r.Get("/institutional-analytics", gradebookHandler.GetInstitutionalAnalytics)
			})
			r.Group(func(r chi.Router) {
				r.Use(gradebook.RequireRole("admin", "staff", "teacher"))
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
		// Curriculum blueprints, defined once per (term, grade, course) by
		// administrators, and each section's progress through them
		r.Route("/syllabus", func(r chi.Router) {
			r.Use(requireAuth)
			// Students and parents (a parent's child is checked to be theirs)
			r.Get("/learner", syllabusHandler.GetLearnerSyllabus)
			r.Group(func(r chi.Router) {
				r.Use(httpx.RequireRole("admin", "staff"))
				r.Get("/curriculum", syllabusHandler.GetCurriculum)
				r.Get("/oversight", syllabusHandler.GetOversight)
			})
			r.Group(func(r chi.Router) {
				r.Use(requireAdmin)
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
			// Staff see a section's checklist from the oversight; teachers only
			// those of courses they teach (checked by the service)
			r.With(httpx.RequireRole("admin", "staff", "teacher")).
				Get("/sections/{section_id}/courses/{course_id}", syllabusHandler.GetSectionCourseSyllabus)
			r.Group(func(r chi.Router) {
				r.Use(httpx.RequireRole("admin", "teacher"))
				r.Get("/teaching", syllabusHandler.ListTeachingClasses)
				r.Put("/sections/{section_id}/topics/{topic_id}/progress", syllabusHandler.SetTopicProgress)
				r.Put("/sections/{section_id}/units/{unit_id}/progress", syllabusHandler.SetUnitProgress)
			})
		})
	})
	return r
}
