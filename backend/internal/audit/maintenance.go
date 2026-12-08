package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// monthsAhead is how many months past this one have partitions waiting,
	// so a missed day or two of maintenance never sends a month's events to
	// the default partition
	monthsAhead = 3
	// maintenanceLockTimeout bounds how long making or dropping a partition
	// waits for its lock on audit_logs. Waiting longer would queue every
	// insert behind it; the next run tries again.
	maintenanceLockTimeout = 5 * time.Second
	// MaintenanceInterval is how often the API runs maintenance
	MaintenanceInterval = 24 * time.Hour
	maintenanceTimeout  = 2 * time.Minute
)

// MaintenanceReport says what a maintenance run did to audit_logs' partitions.
type MaintenanceReport struct {
	// Created are the partitions made ahead of their months
	Created []string
	// Healed are the partitions made for months whose rows had reached the
	// default partition, and moved into them
	Healed []string
	// Blocked are months whose partition still could not be made, because the
	// default partition holds rows of them (written since it was reconciled)
	Blocked []string
	// Dropped are the expired partitions removed
	Dropped []string
	// DefaultPruned is how many expired rows left the default partition
	DefaultPruned int64
	// Skipped is set when another API instance was maintaining the trail
	Skipped bool
}

// maintenanceLockKey is the advisory lock one maintainer holds at a time, so
// API instances never make or drop the same partition at once.
const maintenanceLockKey int64 = 0x61756469745f6d6e // "audit_mn"

// partitionNamePattern is every monthly partition's name, checked before a
// name is ever put into DDL.
var partitionNamePattern = regexp.MustCompile(`^audit_logs_[0-9]{4}_[0-9]{2}$`)

// Maintain keeps audit_logs' partitions in order, as of now (UTC):
//
//  1. Reconciles the default partition: rows of this month and the
//     monthsAhead after it move into partitions of their own, and, with
//     retentionMonths positive, rows older than the retention are dropped.
//  2. Makes the partitions of this month and the monthsAhead after it.
//  3. With retentionMonths positive, detaches and drops every month that
//     ended retentionMonths or more months before this one began.
//
// Each step runs even when one before it failed (a lock not granted in time,
// say), and every failure is returned. pool must connect as the schema owner.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time, retentionMonths int) (MaintenanceReport, error) {
	var report MaintenanceReport
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return report, fmt.Errorf("failed to connect for audit maintenance: %w", err)
	}
	defer conn.Release()

	var locked bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", maintenanceLockKey).Scan(&locked); err != nil {
		return report, fmt.Errorf("failed to take the audit maintenance lock: %w", err)
	}
	if !locked {
		report.Skipped = true
		return report, nil
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", maintenanceLockKey)
	}()

	month := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	horizon := month.AddDate(0, monthsAhead+1, 0)
	var cutoff any // NULL: nothing expires
	if retentionMonths > 0 {
		cutoff = month.AddDate(0, -retentionMonths, 0).Format(time.DateOnly)
	}
	var errs []error

	// 1. Before the months are made, so none is blocked by its own rows
	if err := conn.QueryRow(ctx,
		`SELECT healed_months, pruned_count FROM audit_reconcile_default_partition($1::DATE, $2::DATE, $3::DATE)`,
		month.Format(time.DateOnly), horizon.Format(time.DateOnly), cutoff,
	).Scan(&report.Healed, &report.DefaultPruned); err != nil {
		errs = append(errs, fmt.Errorf("failed to reconcile the default audit partition: %w", err))
	}

	// 2.
	for start := month; start.Before(horizon); start = start.AddDate(0, 1, 0) {
		var status string
		if err := conn.QueryRow(ctx, `SELECT audit_ensure_month_partition($1::DATE)`, start.Format(time.DateOnly)).Scan(&status); err != nil {
			errs = append(errs, fmt.Errorf("failed to make the audit partition for %s: %w", start.Format("2006-01"), err))
			continue
		}
		name := "audit_logs_" + start.Format("2006_01")
		switch status {
		case "created":
			report.Created = append(report.Created, name)
		case "blocked":
			report.Blocked = append(report.Blocked, name)
		}
	}

	// 3.
	if cutoff != nil {
		dropped, err := dropExpired(ctx, conn.Conn(), cutoff)
		report.Dropped = dropped
		if err != nil {
			errs = append(errs, err)
		}
	}
	return report, errors.Join(errs...)
}

// dropExpired detaches and drops every monthly partition that ended on or
// before cutoff, finishing any detach an earlier run left part-way.
func dropExpired(ctx context.Context, conn *pgx.Conn, cutoff any) ([]string, error) {
	rows, err := conn.Query(ctx, `SELECT partition_name, detach_pending FROM audit_list_expired_partitions($1::DATE)`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("failed to list expired audit partitions: %w", err)
	}
	type expired struct {
		name    string
		pending bool
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (expired, error) {
		var e expired
		err := r.Scan(&e.name, &e.pending)
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list expired audit partitions: %w", err)
	}

	var dropped []string
	for _, p := range list {
		if !partitionNamePattern.MatchString(p.name) {
			return dropped, fmt.Errorf("refusing to drop %q: not an audit partition name", p.name)
		}
		table := pgx.Identifier{p.name}.Sanitize()
		if err := detachPartition(ctx, conn, table, p.pending); err != nil {
			return dropped, fmt.Errorf("failed to detach %s: %w", p.name, err)
		}
		if _, err := conn.Exec(ctx, "DROP TABLE IF EXISTS "+table, pgx.QueryExecModeSimpleProtocol); err != nil {
			return dropped, fmt.Errorf("failed to drop %s: %w", p.name, err)
		}
		dropped = append(dropped, p.name)
	}
	return dropped, nil
}

// detachPartition detaches a partition from audit_logs (table is quoted
// already), concurrently where PostgreSQL allows it. It does not allow it in
// a transaction block (25001), nor while the table has a default partition
// (55000), and audit_logs always has one: the plain detach then takes a
// brief exclusive lock, which waits at most the session's lock_timeout. A
// detach interrupted part-way is finished, not started again.
func detachPartition(ctx context.Context, conn *pgx.Conn, table string, pending bool) error {
	detach := "ALTER TABLE audit_logs DETACH PARTITION " + table
	if pending {
		_, err := conn.Exec(ctx, detach+" FINALIZE", pgx.QueryExecModeSimpleProtocol)
		return err
	}
	_, err := conn.Exec(ctx, detach+" CONCURRENTLY", pgx.QueryExecModeSimpleProtocol)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "25001" || pgErr.Code == "55000") {
		_, err = conn.Exec(ctx, detach, pgx.QueryExecModeSimpleProtocol)
	}
	return err
}

// EnsurePartitions runs Maintain once over a short-lived connection to
// databaseURL, which must be the schema owner's (MIGRATION_DATABASE_URL), and
// logs what it did.
func EnsurePartitions(ctx context.Context, databaseURL string, retentionMonths int, logger *slog.Logger) error {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("invalid MIGRATION_DATABASE_URL: %w", err)
	}
	cfg.MaxConns = 1
	cfg.MinConns = 0
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = fmt.Sprint(maintenanceLockTimeout.Milliseconds())
	// Row-level security binds the owner too (FORCE); maintenance looks
	// across institutions, into the default partition
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SELECT set_config('app.bypass_rls', 'on', false)")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	report, err := Maintain(ctx, pool, time.Now(), retentionMonths)
	if report.Skipped {
		logger.Info("audit partition maintenance skipped: another instance is running it")
		return nil
	}
	if len(report.Healed) > 0 || report.DefaultPruned > 0 {
		logger.Info("audit default partition reconciled", "healed", report.Healed, "default_pruned", report.DefaultPruned)
	}
	if len(report.Created) > 0 {
		logger.Info("audit partitions created", "partitions", report.Created)
	}
	if len(report.Blocked) > 0 {
		logger.Warn("audit partitions not created: rows of their months reached audit_logs_default since it was reconciled; the next run moves them", "partitions", report.Blocked)
	}
	if len(report.Dropped) > 0 {
		logger.Info("expired audit partitions dropped", "partitions", report.Dropped, "retention_months", retentionMonths)
	}
	return err
}

// RunMaintenance runs EnsurePartitions every interval until ctx ends, logging
// failures: a failed run is retried at the next.
func RunMaintenance(ctx context.Context, databaseURL string, retentionMonths int, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, maintenanceTimeout)
			if err := EnsurePartitions(runCtx, databaseURL, retentionMonths, logger); err != nil {
				logger.Warn("audit partition maintenance failed", "error", err)
			}
			cancel()
		}
	}
}
