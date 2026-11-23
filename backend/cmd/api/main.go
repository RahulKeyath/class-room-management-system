package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/academic"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/attendance"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/config"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/institution"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/student"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/timetable"
	"github.com/RahulKeyath/class-room-management-system/backend/sql"
)

func main() {
	// ── Load configuration ──────────────────────────────────────────
	cfg := config.Load()
	if cfg.JWTSecret == config.DevJWTSecret {
		log.Println("⚠️ Warning: JWT_SECRET is not set; using the insecure development key")
	}

	// ── Connect to PostgreSQL ───────────────────────────────────────
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("unable to connect to database: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("unable to ping database: %v", err)
	}
	log.Println("✓ Connected to PostgreSQL")

	// ── Apply database migrations ───────────────────────────────────
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	goose.SetBaseFS(sql.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		log.Fatalf("goose dialect error: %v", err)
	}
	if err := goose.Up(db, "schema"); err != nil {
		log.Fatalf("goose migration failed: %v", err)
	}
	log.Println("✓ Database migrations verified and applied")

	// ── Build the router ────────────────────────────────────────────
	r := chi.NewRouter()

	// Middleware
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(corsMiddleware)

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"status":"ok","time":"%s"}`, time.Now().Format(time.RFC3339))
	})

	// Domain routes
	attendanceService := attendance.NewService(pool)
	attendanceHandler := attendance.NewHandler(attendanceService)

	roleService := role.NewService(pool)
	roleHandler := role.NewHandler(roleService)

	// Ensure system permissions are initialized in the database
	if err := roleService.SeedPermissions(ctx); err != nil {
		log.Printf("⚠️ Warning: could not seed permissions: %v", err)
	} else {
		log.Println("✓ Permissions verified/seeded in database")
	}

	institutionService := institution.NewService(pool, roleService)
	institutionHandler := institution.NewHandler(institutionService)

	// Ensure the demo institutions exist so existing demo accounts keep working
	if err := institutionService.SeedDefaults(ctx); err != nil {
		log.Printf("⚠️ Warning: could not seed default institutions: %v", err)
	} else {
		log.Println("✓ Default institutions verified/seeded in database")
	}

	// Ensure every institution has its default roles
	if err := roleService.SeedRoles(ctx); err != nil {
		log.Printf("⚠️ Warning: could not seed default roles: %v", err)
	} else {
		log.Println("✓ Default institutional roles verified/seeded in database")
	}

	academicService := academic.NewService(pool)
	academicHandler := academic.NewHandler(academicService)

	// Ensure every institution has a default academic year and grades
	if err := academicService.SeedDefaults(ctx); err != nil {
		log.Printf("⚠️ Warning: could not seed default academic structure: %v", err)
	} else {
		log.Println("✓ Default academic structure verified/seeded in database")
	}

	authService := auth.NewService(pool, cfg.JWTSecret)
	authHandler := auth.NewHandler(authService)

	// Hashing every demo password can outlast the startup timeout on a fresh database
	seedCtx, seedCancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer seedCancel()

	// Ensure every institution has its demo users
	if err := authService.SeedUsers(seedCtx); err != nil {
		log.Printf("⚠️ Warning: could not seed demo users: %v", err)
	} else {
		log.Println("✓ Demo users verified/seeded in database")
	}

	studentService := student.NewService(pool)
	studentHandler := student.NewHandler(studentService)

	// Link the demo student and parent accounts to student and guardian profiles
	if err := studentService.SeedDemoStudents(seedCtx); err != nil {
		log.Printf("⚠️ Warning: could not seed demo students: %v", err)
	} else {
		log.Println("✓ Demo student and guardian profiles verified/seeded in database")
	}

	staffService := staff.NewService(pool)
	staffHandler := staff.NewHandler(staffService)

	// Seed the course catalog and link the demo teacher and staff accounts to staff profiles
	if err := staffService.SeedDemoStaff(seedCtx); err != nil {
		log.Printf("⚠️ Warning: could not seed demo staff: %v", err)
	} else {
		log.Println("✓ Course catalog and demo staff profiles verified/seeded in database")
	}

	timetableService := timetable.NewService(pool)
	timetableHandler := timetable.NewHandler(timetableService)

	// Seed the standard bell schedule and the demo teacher's weekly timetable
	if err := timetableService.SeedDemoTimetable(seedCtx); err != nil {
		log.Printf("⚠️ Warning: could not seed demo timetable: %v", err)
	} else {
		log.Println("✓ Bell schedules and demo timetable verified/seeded in database")
	}

	// Mark the past week of homeroom attendance in the demo institutions' sections
	if n, err := attendanceService.SeedDemoAttendance(seedCtx); err != nil {
		log.Printf("⚠️ Warning: could not seed demo attendance: %v", err)
	} else {
		log.Printf("✓ Demo attendance verified/seeded in database (%d new records)", n)
	}

	requireAuth := auth.AuthMiddleware(cfg.JWTSecret)

	r.Route("/api/v1", func(r chi.Router) {
		r.Route("/auth", func(r chi.Router) {
			r.Post("/login", authHandler.Login)
			r.With(requireAuth).Get("/me", authHandler.Me)
		})
		r.With(requireAuth).Get("/roles", roleHandler.List)
		r.Route("/institutions", func(r chi.Router) {
			r.Get("/", institutionHandler.List)
			r.With(requireAuth).Post("/", institutionHandler.Create)
		})
		r.Route("/departments", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/", roleHandler.ListDepartments)
			r.Post("/", roleHandler.CreateDepartment)
			r.Delete("/{name}", roleHandler.DeleteDepartment)
		})
		r.Route("/permissions", func(r chi.Router) {
			r.Use(requireAuth)
			r.Get("/", roleHandler.ListPermissions)
			r.Post("/seed", roleHandler.SeedPermissions)
		})
		r.Route("/institutional-roles", func(r chi.Router) {
			r.Get("/", roleHandler.ListAllRoles)
			r.Group(func(r chi.Router) {
				r.Use(requireAuth)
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
	})

	// ── Start HTTP server ───────────────────────────────────────────
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Graceful shutdown
	go func() {
		log.Printf("🚀 API server listening on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("⏳ Shutting down server…")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("server forced to shutdown: %v", err)
	}
	log.Println("✓ Server exited gracefully")
}

// corsMiddleware adds permissive CORS headers for local development.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}
