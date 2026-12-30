package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/config"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/institution"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/storage"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	"github.com/RahulKeyath/class-room-management-system/backend/sql"
)

func main() {
	// ── Load and check configuration ────────────────────────────────
	cfg := config.Load()
	logger := newLogger(cfg)
	slog.SetDefault(logger)

	if err := cfg.Validate(); err != nil {
		fatal("refusing to start with an unsafe configuration", err)
	}
	if cfg.JWTSecret == config.DevJWTSecret {
		logger.Warn("JWT_SECRET is not set; using the insecure development key")
	}

	// ── Apply database migrations (as the schema owner) ─────────────
	migrateCtx, cancelMigrate := context.WithTimeout(context.Background(), 2*time.Minute)
	if err := migrate(migrateCtx, cfg.MigrationDatabaseURL); err != nil {
		cancelMigrate()
		fatal("database migration failed", err)
	}
	cancelMigrate()
	logger.Info("database migrations verified and applied")

	// ── Provision the audit trail's monthly partitions (as the owner) ──
	// A failure is only logged: until a month's partition exists its events
	// land in the default partition, which loses none.
	partitionCtx, cancelPartitions := context.WithTimeout(context.Background(), time.Minute)
	if err := audit.EnsurePartitions(partitionCtx, cfg.MigrationDatabaseURL, cfg.AuditRetentionMonths, logger); err != nil {
		logger.Warn("audit partition maintenance failed", "error", err)
	}
	cancelPartitions()
	maintenanceCtx, stopMaintenance := context.WithCancel(context.Background())
	defer stopMaintenance()
	go audit.RunMaintenance(maintenanceCtx, cfg.MigrationDatabaseURL, cfg.AuditRetentionMonths, audit.MaintenanceInterval, logger)

	// ── Connect to PostgreSQL ───────────────────────────────────────
	connectCtx, cancelConnect := context.WithTimeout(context.Background(), 10*time.Second)
	pool, err := newPool(connectCtx, cfg)
	cancelConnect()
	if err != nil {
		fatal("unable to connect to database", err)
	}
	defer pool.Close()
	logger.Info("connected to PostgreSQL", "max_conns", cfg.DBMaxConns, "min_conns", cfg.DBMinConns)

	// ── Open file storage ───────────────────────────────────────────
	store, err := storage.NewLocalStore(cfg.StorageDir)
	if err != nil {
		fatal("unable to open file storage", err)
	}
	defer store.Close()
	logger.Info("file storage ready", "dir", cfg.StorageDir)

	a := newApp(cfg, pool, logger, withStore(store))

	// ── Seed reference and demo data ────────────────────────────────
	// Hashing every demo password can take a while on a fresh database.
	// Seeding spans institutions, so it runs outside row-level security.
	seedCtx, cancelSeed := context.WithTimeout(tenant.System(context.Background()), 2*time.Minute)
	a.seed(seedCtx)
	cancelSeed()

	// ── Start HTTP server ───────────────────────────────────────────
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           a.router(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// Room for the slowest request (RequestTimeout) to finish writing
		WriteTimeout: cfg.RequestTimeout + 5*time.Second,
		IdleTimeout:  60 * time.Second,
		ErrorLog:     slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	go func() {
		logger.Info("API server listening", "port", cfg.Port, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal("server error", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("shutting down server")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		fatal("server forced to shut down", err)
	}
	stopMaintenance()
	// Every request has finished; what they queued for the audit trail is
	// written before the pool closes (deferred above)
	if err := a.auditWriter.Close(shutdownCtx); err != nil {
		logger.Warn("audit events left unwritten at shutdown", "error", err)
	}
	logger.Info("server exited gracefully")
}

// seed makes sure the permission catalog is current and, when demo seeding is
// enabled, that the demo institutions and their records exist. Failures are
// logged rather than fatal, as before: the API still serves what exists.
func (a *app) seed(ctx context.Context) {
	step := func(name string, fn func() error) {
		if err := fn(); err != nil {
			a.logger.Warn("seeding step failed", "step", name, "error", err)
			return
		}
		a.logger.Info("seeded", "step", name)
	}
	counted := func(name string, fn func() (int64, error)) {
		n, err := fn()
		if err != nil {
			a.logger.Warn("seeding step failed", "step", name, "error", err)
			return
		}
		a.logger.Info("seeded", "step", name, "new_records", n)
	}

	// The platform-wide permission catalog is not demo data
	step("permissions", func() error { return a.roleService.SeedPermissions(ctx) })

	if !a.cfg.EnableDemoSeed {
		a.logger.Info("demo seeding is disabled (ENABLE_DEMO_SEED)")
		return
	}
	step("demo institutions", func() error { return a.institutionService.SeedDefaults(ctx) })
	step("default roles", func() error { return a.roleService.SeedRoles(ctx) })
	step("default academic structure", func() error { return a.academicService.SeedDefaults(ctx) })
	counted("staff leave types", func() (int64, error) { return a.staffAttendanceService.SeedDefaults(ctx) })
	// Demo accounts have published passwords, so only the demo institutions get them
	step("demo users", func() error { return a.authService.SeedUsers(ctx, institution.DemoDomains()) })
	step("demo students and guardians", func() error { return a.studentService.SeedDemoStudents(ctx) })
	step("course catalog and demo staff", func() error { return a.staffService.SeedDemoStaff(ctx) })
	step("bell schedules and demo timetable", func() error { return a.timetableService.SeedDemoTimetable(ctx) })
	counted("demo attendance", func() (int64, error) { return a.attendanceService.SeedDemoAttendance(ctx) })
	counted("demo gradebook", func() (int64, error) { return a.gradebookService.SeedDemoGradebook(ctx) })
	counted("demo syllabus", func() (int64, error) { return a.syllabusService.SeedDemoSyllabus(ctx) })
	counted("demo venues and schedules", func() (int64, error) {
		return a.schedulingService.SeedDemoSchedules(ctx, institution.DemoDomains())
	})
}

// newPool opens the pool requests are served from. Every connection taken
// from it carries the institution of the request it serves (package tenant).
func newPool(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid DATABASE_URL: %w", err)
	}
	poolCfg.MaxConns = cfg.DBMaxConns
	poolCfg.MinConns = cfg.DBMinConns
	// Connections are recycled every half hour (jittered, so they do not all
	// reconnect at once), keeping load spread across database restarts and
	// failovers; idle ones above MinConns close after five minutes.
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnLifetimeJitter = 5 * time.Minute
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.HealthCheckPeriod = time.Minute
	if cfg.DBStatementTimeout > 0 {
		// Set once per connection at startup, not per query
		poolCfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(cfg.DBStatementTimeout.Milliseconds(), 10)
	}
	tenant.ConfigurePool(poolCfg)

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("unable to ping database: %w", err)
	}
	return pool, nil
}

// migrate applies pending migrations over a short-lived connection as the
// schema owner. Its sessions bypass row-level security, so data migrations
// see every institution.
func migrate(ctx context.Context, databaseURL string) error {
	poolCfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("invalid MIGRATION_DATABASE_URL: %w", err)
	}
	poolCfg.MaxConns = 2
	poolCfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SELECT set_config('app.bypass_rls', 'on', false)")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	goose.SetBaseFS(sql.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return goose.UpContext(ctx, db, "schema")
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: logLevel(os.Getenv("LOG_LEVEL"))}
	if cfg.IsProduction() {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func logLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func fatal(msg string, err error) {
	slog.Error(msg, "error", err)
	os.Exit(1)
}
