-- ============================================================
-- staff_attendance.sql — sqlc queries for the staff register, self
-- check-in, leave and its approval, and substitute coverage
-- ============================================================
--
-- The register is sparse: staff_attendance_records holds a row only for a
-- day someone marked, a check-in, or an approved leave. A day's register is
-- the institution's staff left-joined to that day's rows, read on demand.
--
-- Leave requests are listed with one column block, copied verbatim between
-- its markers so every list and detail row converts into one another;
-- staffattendance_test.go fails if the copies drift apart.
--
--   staff_leave_columns: a leave request as every read returns it.

-- ── Policy and leave types ─────────────────────────────────────

-- name: GetStaffAttendancePolicy :one
SELECT p.institution_id, p.work_days, p.work_start_time, p.late_grace_minutes, p.half_day_minutes,
       p.allow_self_checkin, p.updated_by_user_id, p.updated_at
FROM staff_attendance_policies p
WHERE p.institution_id = sqlc.arg(institution_id)::INT;

-- name: UpsertStaffAttendancePolicy :one
INSERT INTO staff_attendance_policies (
    institution_id, work_days, work_start_time, late_grace_minutes, half_day_minutes,
    allow_self_checkin, updated_by_user_id, updated_at
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(work_days)::SMALLINT[], sqlc.arg(work_start_time)::TIME,
    sqlc.arg(late_grace_minutes)::INT, sqlc.arg(half_day_minutes)::INT, sqlc.arg(allow_self_checkin)::BOOLEAN,
    sqlc.narg(updated_by_user_id)::BIGINT, NOW()
)
ON CONFLICT (institution_id) DO UPDATE
SET work_days = EXCLUDED.work_days,
    work_start_time = EXCLUDED.work_start_time,
    late_grace_minutes = EXCLUDED.late_grace_minutes,
    half_day_minutes = EXCLUDED.half_day_minutes,
    allow_self_checkin = EXCLUDED.allow_self_checkin,
    updated_by_user_id = EXCLUDED.updated_by_user_id,
    updated_at = NOW()
RETURNING institution_id, work_days, work_start_time, late_grace_minutes, half_day_minutes,
          allow_self_checkin, updated_by_user_id, updated_at;

-- The standard leave types, for one institution (or, given none, every
-- institution) that has no leave types at all yet
-- name: SeedDefaultStaffLeaveTypes :execrows
INSERT INTO staff_leave_types (institution_id, code, name, annual_quota, is_paid, requires_reason)
SELECT i.id, d.code, d.name, d.annual_quota, d.is_paid, d.requires_reason
FROM institutions i
CROSS JOIN (VALUES
    ('casual', 'Casual Leave', 12.0, TRUE, TRUE),
    ('sick', 'Sick / Medical Leave', 10.0, TRUE, TRUE),
    ('earned', 'Earned Leave', 15.0, TRUE, TRUE),
    ('duty', 'Official / On Duty', 30.0, TRUE, TRUE),
    ('unpaid', 'Unpaid Leave', 60.0, FALSE, TRUE)
) AS d(code, name, annual_quota, is_paid, requires_reason)
WHERE (sqlc.narg(institution_id)::INT IS NULL OR i.id = sqlc.narg(institution_id)::INT)
  AND NOT EXISTS (SELECT 1 FROM staff_leave_types x WHERE x.institution_id = i.id)
ON CONFLICT (institution_id, code) DO NOTHING;

-- name: ListStaffLeaveTypes :many
SELECT lt.id, lt.code, lt.name, lt.annual_quota::FLOAT8 AS annual_quota, lt.is_paid, lt.requires_reason,
       lt.status, lt.created_at, lt.updated_at
FROM staff_leave_types lt
WHERE lt.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.arg(include_archived)::BOOLEAN OR lt.status = 'active')
ORDER BY lt.status ASC, lt.name ASC, lt.id ASC
LIMIT 200;

-- name: GetStaffLeaveType :one
SELECT lt.id, lt.code, lt.name, lt.annual_quota::FLOAT8 AS annual_quota, lt.is_paid, lt.requires_reason,
       lt.status, lt.created_at, lt.updated_at
FROM staff_leave_types lt
WHERE lt.id = sqlc.arg(id)::BIGINT AND lt.institution_id = sqlc.arg(institution_id)::INT;

-- name: CreateStaffLeaveType :one
INSERT INTO staff_leave_types (institution_id, code, name, annual_quota, is_paid, requires_reason)
VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(code)::TEXT, sqlc.arg(name)::TEXT,
    sqlc.arg(annual_quota)::FLOAT8, sqlc.arg(is_paid)::BOOLEAN, sqlc.arg(requires_reason)::BOOLEAN
)
RETURNING id, code, name, annual_quota::FLOAT8 AS annual_quota, is_paid, requires_reason, status, created_at, updated_at;

-- name: UpdateStaffLeaveType :one
UPDATE staff_leave_types
SET name = sqlc.arg(name)::TEXT,
    annual_quota = sqlc.arg(annual_quota)::FLOAT8,
    is_paid = sqlc.arg(is_paid)::BOOLEAN,
    requires_reason = sqlc.arg(requires_reason)::BOOLEAN,
    status = sqlc.arg(status)::TEXT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
RETURNING id, code, name, annual_quota::FLOAT8 AS annual_quota, is_paid, requires_reason, status, created_at, updated_at;

-- ── Staff ──────────────────────────────────────────────────────

-- The member of staff an account is
-- name: GetStaffAttendanceMemberByUser :one
SELECT sp.id, sp.user_id, u.full_name, sp.employee_id, sp.designation, sp.department_id,
       COALESCE(d.name, '')::TEXT AS department_name, sp.status, sp.joining_date
FROM staff_profiles sp
JOIN users u ON u.id = sp.user_id AND u.institution_id = sp.institution_id
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
WHERE sp.institution_id = sqlc.arg(institution_id)::INT AND sp.user_id = sqlc.arg(user_id)::BIGINT;

-- name: GetStaffAttendanceMember :one
SELECT sp.id, sp.user_id, u.full_name, sp.employee_id, sp.designation, sp.department_id,
       COALESCE(d.name, '')::TEXT AS department_name, sp.status, sp.joining_date
FROM staff_profiles sp
JOIN users u ON u.id = sp.user_id AND u.institution_id = sp.institution_id
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
WHERE sp.institution_id = sqlc.arg(institution_id)::INT AND sp.id = sqlc.arg(id)::BIGINT;

-- name: ListStaffAttendanceMembersByIDs :many
SELECT sp.id, sp.user_id, u.full_name, sp.status, sp.joining_date
FROM staff_profiles sp
JOIN users u ON u.id = sp.user_id AND u.institution_id = sp.institution_id
WHERE sp.institution_id = sqlc.arg(institution_id)::INT AND sp.id = ANY (sqlc.arg(ids)::BIGINT[]);

-- name: ListStaffAttendanceDepartments :many
SELECT d.id, d.name
FROM departments d
WHERE d.institution_id = sqlc.arg(institution_id)::INT
ORDER BY d.name ASC, d.id ASC
LIMIT 200;

-- The accounts that decide leave: active, in an active role granting
-- staff_attendance.manage
-- name: ListStaffAttendanceManagerUserIDs :many
SELECT u.id
FROM users u
JOIN roles r ON r.id = u.role_id AND r.institution_id = u.institution_id
JOIN role_permissions rp ON rp.role_id = r.id
WHERE u.institution_id = sqlc.arg(institution_id)::INT
  AND u.status = 'active'
  AND r.status = 'active'
  AND rp.permission_id = 'staff_attendance.manage'
ORDER BY u.id ASC
LIMIT sqlc.arg(page_limit)::INT;

-- name: CountActiveStaffAttendanceManagers :one
SELECT COUNT(*)::INT AS managers
FROM users u
JOIN roles r ON r.id = u.role_id AND r.institution_id = u.institution_id
JOIN role_permissions rp ON rp.role_id = r.id
WHERE u.institution_id = sqlc.arg(institution_id)::INT
  AND u.status = 'active'
  AND r.status = 'active'
  AND rp.permission_id = 'staff_attendance.manage';

-- ── The daily register ─────────────────────────────────────────

-- One day's register, a page at a time by name: the institution's current
-- staff (and anyone with a row that day), each with that day's row if any
-- name: ListStaffRegisterPage :many
SELECT sp.id AS staff_id, sp.user_id, u.full_name, sp.employee_id, sp.designation, sp.department_id,
       COALESCE(d.name, '')::TEXT AS department_name, sp.status AS staff_status,
       COALESCE(r.id, 0)::BIGINT AS record_id,
       COALESCE(r.status, '')::TEXT AS attendance_status,
       r.check_in_at, r.check_out_at,
       COALESCE(r.work_minutes, -1)::INT AS work_minutes,
       COALESCE(r.source, '')::TEXT AS source,
       COALESCE(r.leave_request_id, 0)::BIGINT AS leave_request_id,
       COALESCE(r.remarks, '')::TEXT AS remarks,
       COALESCE(mu.full_name, '')::TEXT AS marked_by_name,
       r.updated_at AS record_updated_at
FROM staff_profiles sp
JOIN users u ON u.id = sp.user_id AND u.institution_id = sp.institution_id
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
LEFT JOIN staff_attendance_records r
       ON r.institution_id = sp.institution_id AND r.staff_id = sp.id
      AND r.attendance_date = sqlc.arg(attendance_date)::DATE
LEFT JOIN users mu ON mu.id = r.marked_by_user_id
WHERE sp.institution_id = sqlc.arg(institution_id)::INT
  AND ((sp.status IN ('active', 'on_leave') AND sp.joining_date <= sqlc.arg(attendance_date)::DATE) OR r.id IS NOT NULL)
  AND (sqlc.narg(department_id)::INT IS NULL OR sp.department_id = sqlc.narg(department_id)::INT)
  AND (sqlc.narg(status)::TEXT IS NULL
       OR (sqlc.narg(status)::TEXT = 'unmarked' AND r.id IS NULL)
       OR r.status = sqlc.narg(status)::TEXT)
  AND (sqlc.narg(search)::TEXT IS NULL
       OR u.full_name ILIKE sqlc.narg(search)::TEXT
       OR sp.employee_id ILIKE sqlc.narg(search)::TEXT
       OR sp.designation ILIKE sqlc.narg(search)::TEXT)
  AND (sqlc.narg(after_name)::TEXT IS NULL
       OR (u.full_name, sp.id) > (sqlc.narg(after_name)::TEXT, sqlc.arg(after_id)::BIGINT))
ORDER BY u.full_name ASC, sp.id ASC
LIMIT sqlc.arg(page_limit)::INT;

-- How a day's register stands, by status (same staff as the page above)
-- name: GetStaffRegisterCounts :one
SELECT COUNT(*)::INT AS total,
       COUNT(*) FILTER (WHERE r.id IS NULL)::INT AS unmarked,
       COUNT(*) FILTER (WHERE r.status = 'present')::INT AS present,
       COUNT(*) FILTER (WHERE r.status = 'late')::INT AS late,
       COUNT(*) FILTER (WHERE r.status = 'absent')::INT AS absent,
       COUNT(*) FILTER (WHERE r.status = 'half_day')::INT AS half_day,
       COUNT(*) FILTER (WHERE r.status = 'on_leave')::INT AS on_leave,
       COUNT(*) FILTER (WHERE r.status = 'holiday')::INT AS holiday,
       COUNT(*) FILTER (WHERE r.status = 'on_duty')::INT AS on_duty
FROM staff_profiles sp
LEFT JOIN staff_attendance_records r
       ON r.institution_id = sp.institution_id AND r.staff_id = sp.id
      AND r.attendance_date = sqlc.arg(attendance_date)::DATE
WHERE sp.institution_id = sqlc.arg(institution_id)::INT
  AND ((sp.status IN ('active', 'on_leave') AND sp.joining_date <= sqlc.arg(attendance_date)::DATE) OR r.id IS NOT NULL)
  AND (sqlc.narg(department_id)::INT IS NULL OR sp.department_id = sqlc.narg(department_id)::INT);

-- A day's rows for the staff a register save names, locked for the save
-- name: GetStaffDayRecordsForUpdate :many
SELECT r.id, r.staff_id, r.status, r.source, r.leave_request_id, r.check_in_at, r.check_out_at
FROM staff_attendance_records r
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  AND r.attendance_date = sqlc.arg(attendance_date)::DATE
  AND r.staff_id = ANY (sqlc.arg(staff_ids)::BIGINT[])
FOR UPDATE;

-- A register save: one row per member of staff, the day's row replaced.
-- A day it overrides is no longer the leave's: the link to the request is
-- cut, so the register's word is what cover and clash checks go by
-- name: UpsertStaffRegisterBatch :many
INSERT INTO staff_attendance_records (
    institution_id, staff_id, attendance_date, status, check_in_at, check_out_at, work_minutes,
    source, remarks, marked_by_user_id
)
SELECT sqlc.arg(institution_id)::INT, e.staff_id, sqlc.arg(attendance_date)::DATE, e.status,
       e.check_in_at, e.check_out_at, NULLIF(e.work_minutes, -1), 'register', e.remarks,
       sqlc.arg(marked_by_user_id)::BIGINT
FROM (
    -- Arrays of equal length, unnested side by side into rows
    SELECT
        unnest(sqlc.arg(staff_ids)::BIGINT[]) AS staff_id,
        unnest(sqlc.arg(statuses)::TEXT[]) AS status,
        unnest(sqlc.arg(check_ins)::TIMESTAMPTZ[]) AS check_in_at,
        unnest(sqlc.arg(check_outs)::TIMESTAMPTZ[]) AS check_out_at,
        unnest(sqlc.arg(work_minutes)::INT[]) AS work_minutes,
        unnest(sqlc.arg(remarks)::TEXT[]) AS remarks
) e
ON CONFLICT (institution_id, staff_id, attendance_date) DO UPDATE
SET status = EXCLUDED.status,
    check_in_at = EXCLUDED.check_in_at,
    check_out_at = EXCLUDED.check_out_at,
    work_minutes = EXCLUDED.work_minutes,
    source = 'register',
    leave_request_id = NULL,
    remarks = EXCLUDED.remarks,
    marked_by_user_id = EXCLUDED.marked_by_user_id,
    updated_at = NOW()
RETURNING id, staff_id, status;

-- ── One member of staff's days ─────────────────────────────────

-- name: GetStaffAttendanceDay :one
SELECT r.id, r.staff_id, r.attendance_date, r.status, r.check_in_at, r.check_out_at, r.work_minutes,
       r.source, r.leave_request_id, r.remarks, r.updated_at
FROM staff_attendance_records r
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  AND r.staff_id = sqlc.arg(staff_id)::BIGINT
  AND r.attendance_date = sqlc.arg(attendance_date)::DATE;

-- name: GetStaffAttendanceDayForUpdate :one
SELECT r.id, r.staff_id, r.attendance_date, r.status, r.check_in_at, r.check_out_at, r.work_minutes,
       r.source, r.leave_request_id, r.remarks, r.updated_at
FROM staff_attendance_records r
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  AND r.staff_id = sqlc.arg(staff_id)::BIGINT
  AND r.attendance_date = sqlc.arg(attendance_date)::DATE
FOR UPDATE;

-- A first check-in of the day; nothing when the day has a row already
-- name: InsertStaffCheckIn :one
INSERT INTO staff_attendance_records (
    institution_id, staff_id, attendance_date, status, check_in_at, source, marked_by_user_id
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(staff_id)::BIGINT, sqlc.arg(attendance_date)::DATE,
    sqlc.arg(status)::TEXT, sqlc.arg(check_in_at)::TIMESTAMPTZ, 'self_checkin', sqlc.arg(marked_by_user_id)::BIGINT
)
ON CONFLICT (institution_id, staff_id, attendance_date) DO NOTHING
RETURNING id;

-- A check-in on a day already marked (a register's row, a half day's leave)
-- name: SetStaffCheckIn :exec
UPDATE staff_attendance_records
SET status = sqlc.arg(status)::TEXT,
    check_in_at = sqlc.arg(check_in_at)::TIMESTAMPTZ,
    source = CASE WHEN source = 'leave_approval' THEN source ELSE 'self_checkin' END,
    marked_by_user_id = sqlc.arg(marked_by_user_id)::BIGINT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: SetStaffCheckOut :exec
UPDATE staff_attendance_records
SET status = sqlc.arg(status)::TEXT,
    check_out_at = sqlc.arg(check_out_at)::TIMESTAMPTZ,
    work_minutes = sqlc.arg(work_minutes)::INT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- One member of staff's days in a window, newest first (a month at most)
-- name: ListStaffAttendanceHistory :many
SELECT r.id, r.attendance_date, r.status, r.check_in_at, r.check_out_at, r.work_minutes, r.source,
       r.leave_request_id, r.remarks, COALESCE(mu.full_name, '')::TEXT AS marked_by_name, r.updated_at
FROM staff_attendance_records r
LEFT JOIN users mu ON mu.id = r.marked_by_user_id
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  AND r.staff_id = sqlc.arg(staff_id)::BIGINT
  AND r.attendance_date >= sqlc.arg(from_date)::DATE
  AND r.attendance_date <= sqlc.arg(to_date)::DATE
ORDER BY r.attendance_date DESC
LIMIT 62;

-- ── Leave ──────────────────────────────────────────────────────

-- Serializes one member of staff's leave for the rest of the transaction:
-- applying, approving and cancelling, so overlaps and quotas hold
-- name: LockStaffLeave :exec
SELECT pg_advisory_xact_lock(hashtextextended(
    'staff_leave:' || sqlc.arg(institution_id)::INT::TEXT || ':' || sqlc.arg(staff_id)::BIGINT::TEXT, 0));

-- Live leave of one member of staff overlapping a window
-- name: ListOverlappingStaffLeave :many
SELECT l.id, l.start_date, l.end_date, l.is_half_day, l.half_day_session, l.status
FROM staff_leave_requests l
WHERE l.institution_id = sqlc.arg(institution_id)::INT
  AND l.staff_id = sqlc.arg(staff_id)::BIGINT
  AND l.status IN ('pending', 'approved')
  AND l.start_date <= sqlc.arg(end_date)::DATE
  AND l.end_date >= sqlc.arg(start_date)::DATE
  AND l.id <> sqlc.arg(exclude_id)::BIGINT
ORDER BY l.start_date ASC, l.id ASC
LIMIT 20;

-- Days of one leave type a member of staff has taken (approved) and asked
-- for (pending) in a year, by the year each leave starts in
-- name: SumStaffLeaveDays :one
SELECT COALESCE(SUM(l.days_count) FILTER (WHERE l.status = 'approved'), 0)::FLOAT8 AS approved_days,
       COALESCE(SUM(l.days_count) FILTER (WHERE l.status = 'pending'), 0)::FLOAT8 AS pending_days
FROM staff_leave_requests l
WHERE l.institution_id = sqlc.arg(institution_id)::INT
  AND l.staff_id = sqlc.arg(staff_id)::BIGINT
  AND l.leave_type_id = sqlc.arg(leave_type_id)::BIGINT
  AND l.status IN ('pending', 'approved')
  AND l.start_date >= sqlc.arg(year_start)::DATE
  AND l.start_date < sqlc.arg(year_end)::DATE
  AND l.id <> sqlc.arg(exclude_id)::BIGINT;

-- Every leave type with what one member of staff has used of it in a year:
-- active types, and archived ones it still has leave of
-- name: ListStaffLeaveBalances :many
SELECT lt.id, lt.code, lt.name, lt.annual_quota::FLOAT8 AS annual_quota, lt.is_paid, lt.requires_reason, lt.status,
       COALESCE(SUM(l.days_count) FILTER (WHERE l.status = 'approved'), 0)::FLOAT8 AS used_days,
       COALESCE(SUM(l.days_count) FILTER (WHERE l.status = 'pending'), 0)::FLOAT8 AS pending_days
FROM staff_leave_types lt
LEFT JOIN staff_leave_requests l
       ON l.institution_id = lt.institution_id AND l.leave_type_id = lt.id
      AND l.staff_id = sqlc.arg(staff_id)::BIGINT
      AND l.status IN ('pending', 'approved')
      AND l.start_date >= sqlc.arg(year_start)::DATE
      AND l.start_date < sqlc.arg(year_end)::DATE
WHERE lt.institution_id = sqlc.arg(institution_id)::INT
GROUP BY lt.id
HAVING lt.status = 'active' OR COUNT(l.id) > 0
ORDER BY lt.name ASC, lt.id ASC;

-- name: CreateStaffLeaveRequest :one
INSERT INTO staff_leave_requests (
    institution_id, staff_id, leave_type_id, start_date, end_date, is_half_day, half_day_session,
    days_count, reason
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(staff_id)::BIGINT, sqlc.arg(leave_type_id)::BIGINT,
    sqlc.arg(start_date)::DATE, sqlc.arg(end_date)::DATE, sqlc.arg(is_half_day)::BOOLEAN,
    sqlc.arg(half_day_session)::TEXT, sqlc.arg(days_count)::FLOAT8, sqlc.arg(reason)::TEXT
)
RETURNING id;

-- name: GetStaffLeaveRequestForUpdate :one
SELECT l.id, l.staff_id, l.leave_type_id, l.start_date, l.end_date, l.is_half_day, l.half_day_session,
       l.days_count::FLOAT8 AS days_count, l.status
FROM staff_leave_requests l
WHERE l.id = sqlc.arg(id)::BIGINT AND l.institution_id = sqlc.arg(institution_id)::INT
FOR UPDATE;

-- name: GetStaffLeaveRequest :one
SELECT
    -- shared:staff_leave_columns:begin
    l.id, l.staff_id, sp.user_id AS staff_user_id, u.full_name AS staff_name, sp.employee_id,
    sp.designation, COALESCE(d.name, '')::TEXT AS department_name,
    l.leave_type_id, lt.code AS leave_type_code, lt.name AS leave_type_name, lt.is_paid,
    l.start_date, l.end_date, l.is_half_day, l.half_day_session, l.days_count::FLOAT8 AS days_count,
    l.reason, l.status, COALESCE(l.reviewed_by_user_id, 0)::BIGINT AS reviewed_by_user_id,
    COALESCE(ru.full_name, '')::TEXT AS reviewer_name, l.reviewed_at, l.review_note,
    l.created_at, l.updated_at
    -- shared:staff_leave_columns:end
FROM staff_leave_requests l
JOIN staff_profiles sp ON sp.id = l.staff_id AND sp.institution_id = l.institution_id
JOIN users u ON u.id = sp.user_id
JOIN staff_leave_types lt ON lt.id = l.leave_type_id AND lt.institution_id = l.institution_id
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
LEFT JOIN users ru ON ru.id = l.reviewed_by_user_id
WHERE l.id = sqlc.arg(id)::BIGINT AND l.institution_id = sqlc.arg(institution_id)::INT;

-- The approval queue: newest first, filtered
-- name: ListStaffLeaveRequestsPage :many
SELECT
    -- shared:staff_leave_columns:begin
    l.id, l.staff_id, sp.user_id AS staff_user_id, u.full_name AS staff_name, sp.employee_id,
    sp.designation, COALESCE(d.name, '')::TEXT AS department_name,
    l.leave_type_id, lt.code AS leave_type_code, lt.name AS leave_type_name, lt.is_paid,
    l.start_date, l.end_date, l.is_half_day, l.half_day_session, l.days_count::FLOAT8 AS days_count,
    l.reason, l.status, COALESCE(l.reviewed_by_user_id, 0)::BIGINT AS reviewed_by_user_id,
    COALESCE(ru.full_name, '')::TEXT AS reviewer_name, l.reviewed_at, l.review_note,
    l.created_at, l.updated_at
    -- shared:staff_leave_columns:end
FROM staff_leave_requests l
JOIN staff_profiles sp ON sp.id = l.staff_id AND sp.institution_id = l.institution_id
JOIN users u ON u.id = sp.user_id
JOIN staff_leave_types lt ON lt.id = l.leave_type_id AND lt.institution_id = l.institution_id
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
LEFT JOIN users ru ON ru.id = l.reviewed_by_user_id
WHERE l.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(status)::TEXT IS NULL OR l.status = sqlc.narg(status)::TEXT)
  AND (sqlc.narg(staff_id)::BIGINT IS NULL OR l.staff_id = sqlc.narg(staff_id)::BIGINT)
  AND (sqlc.narg(department_id)::INT IS NULL OR sp.department_id = sqlc.narg(department_id)::INT)
  AND (sqlc.narg(from_date)::DATE IS NULL OR l.end_date >= sqlc.narg(from_date)::DATE)
  AND (sqlc.narg(to_date)::DATE IS NULL OR l.start_date <= sqlc.narg(to_date)::DATE)
  AND (sqlc.narg(search)::TEXT IS NULL
       OR u.full_name ILIKE sqlc.narg(search)::TEXT
       OR sp.employee_id ILIKE sqlc.narg(search)::TEXT)
  AND (sqlc.narg(after_created)::TIMESTAMPTZ IS NULL
       OR (l.created_at, l.id) < (sqlc.narg(after_created)::TIMESTAMPTZ, sqlc.arg(after_id)::BIGINT))
ORDER BY l.created_at DESC, l.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- One member of staff's own leave: latest start first
-- name: ListMyStaffLeaveRequestsPage :many
SELECT
    -- shared:staff_leave_columns:begin
    l.id, l.staff_id, sp.user_id AS staff_user_id, u.full_name AS staff_name, sp.employee_id,
    sp.designation, COALESCE(d.name, '')::TEXT AS department_name,
    l.leave_type_id, lt.code AS leave_type_code, lt.name AS leave_type_name, lt.is_paid,
    l.start_date, l.end_date, l.is_half_day, l.half_day_session, l.days_count::FLOAT8 AS days_count,
    l.reason, l.status, COALESCE(l.reviewed_by_user_id, 0)::BIGINT AS reviewed_by_user_id,
    COALESCE(ru.full_name, '')::TEXT AS reviewer_name, l.reviewed_at, l.review_note,
    l.created_at, l.updated_at
    -- shared:staff_leave_columns:end
FROM staff_leave_requests l
JOIN staff_profiles sp ON sp.id = l.staff_id AND sp.institution_id = l.institution_id
JOIN users u ON u.id = sp.user_id
JOIN staff_leave_types lt ON lt.id = l.leave_type_id AND lt.institution_id = l.institution_id
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
LEFT JOIN users ru ON ru.id = l.reviewed_by_user_id
WHERE l.institution_id = sqlc.arg(institution_id)::INT
  AND l.staff_id = sqlc.arg(staff_id)::BIGINT
  AND (sqlc.narg(status)::TEXT IS NULL OR l.status = sqlc.narg(status)::TEXT)
  AND (sqlc.narg(after_start)::DATE IS NULL
       OR (l.start_date, l.id) < (sqlc.narg(after_start)::DATE, sqlc.arg(after_id)::BIGINT))
ORDER BY l.start_date DESC, l.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- name: CountPendingStaffLeave :one
SELECT COUNT(*)::INT AS pending
FROM staff_leave_requests l
WHERE l.institution_id = sqlc.arg(institution_id)::INT
  AND l.status = 'pending'
  AND (sqlc.narg(staff_id)::BIGINT IS NULL OR l.staff_id = sqlc.narg(staff_id)::BIGINT);

-- A pending request approved or rejected; nothing when it is no longer pending
-- name: DecideStaffLeaveRequest :one
UPDATE staff_leave_requests
SET status = sqlc.arg(status)::TEXT,
    reviewed_by_user_id = sqlc.arg(reviewed_by_user_id)::BIGINT,
    reviewed_at = NOW(),
    review_note = sqlc.arg(review_note)::TEXT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT AND status = 'pending'
RETURNING id;

-- name: CancelStaffLeaveRequest :one
UPDATE staff_leave_requests
SET status = 'cancelled', updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
  AND status IN ('pending', 'approved')
RETURNING id;

-- An approved leave's days on the register (holidays stay holidays)
-- name: ApplyStaffLeaveToRegister :execrows
INSERT INTO staff_attendance_records (
    institution_id, staff_id, attendance_date, status, source, leave_request_id, remarks, marked_by_user_id
)
SELECT sqlc.arg(institution_id)::INT, sqlc.arg(staff_id)::BIGINT, d.day, sqlc.arg(status)::TEXT,
       'leave_approval', sqlc.arg(leave_request_id)::BIGINT, sqlc.arg(remarks)::TEXT,
       sqlc.arg(marked_by_user_id)::BIGINT
FROM (SELECT unnest(sqlc.arg(days)::DATE[]) AS day) d
ON CONFLICT (institution_id, staff_id, attendance_date) DO UPDATE
SET status = EXCLUDED.status,
    -- A day on leave has no times; a half day keeps the ones it has
    check_in_at = CASE WHEN EXCLUDED.status = 'on_leave' THEN NULL ELSE staff_attendance_records.check_in_at END,
    check_out_at = CASE WHEN EXCLUDED.status = 'on_leave' THEN NULL ELSE staff_attendance_records.check_out_at END,
    work_minutes = CASE WHEN EXCLUDED.status = 'on_leave' THEN NULL ELSE staff_attendance_records.work_minutes END,
    source = 'leave_approval',
    leave_request_id = EXCLUDED.leave_request_id,
    remarks = EXCLUDED.remarks,
    marked_by_user_id = EXCLUDED.marked_by_user_id,
    updated_at = NOW()
WHERE staff_attendance_records.status <> 'holiday';

-- When one half of a day off both halves of is cancelled, the half still
-- approved goes back on the register as a half day; a day the register
-- overrides is left as it was marked
-- name: RestoreStaffHalfDayLeave :execrows
INSERT INTO staff_attendance_records (
    institution_id, staff_id, attendance_date, status, source, leave_request_id, remarks, marked_by_user_id
)
SELECT l.institution_id, l.staff_id, l.start_date, 'half_day', 'leave_approval', l.id,
       LEFT('Leave: ' || lt.name, 300), sqlc.arg(marked_by_user_id)::BIGINT
FROM staff_leave_requests l
JOIN staff_leave_types lt ON lt.id = l.leave_type_id AND lt.institution_id = l.institution_id
WHERE l.institution_id = sqlc.arg(institution_id)::INT
  AND l.id = sqlc.arg(leave_request_id)::BIGINT
  AND l.status = 'approved'
  AND l.is_half_day
ON CONFLICT (institution_id, staff_id, attendance_date) DO UPDATE
SET status = 'half_day',
    source = 'leave_approval',
    leave_request_id = EXCLUDED.leave_request_id,
    remarks = EXCLUDED.remarks,
    marked_by_user_id = EXCLUDED.marked_by_user_id,
    updated_at = NOW()
WHERE staff_attendance_records.source = 'leave_approval';

-- A cancelled leave's days come off the register: a day the member of
-- staff checked in on stays, as a day present
-- name: DetachStaffLeaveCheckedInDays :execrows
UPDATE staff_attendance_records
SET status = 'present', source = 'self_checkin', leave_request_id = NULL, updated_at = NOW()
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND leave_request_id = sqlc.arg(leave_request_id)::BIGINT
  AND source = 'leave_approval'
  AND check_in_at IS NOT NULL;

-- name: RemoveStaffLeaveFromRegister :execrows
DELETE FROM staff_attendance_records
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND leave_request_id = sqlc.arg(leave_request_id)::BIGINT
  AND source = 'leave_approval';

-- Cover still to come for a leave that no longer stands is released
-- name: CancelStaffLeaveCoverages :many
UPDATE staff_substitute_coverages
SET status = 'cancelled',
    note = LEFT(CASE WHEN note = '' THEN sqlc.arg(note)::TEXT ELSE note || ' · ' || sqlc.arg(note)::TEXT END, 300),
    updated_at = NOW()
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND leave_request_id = sqlc.arg(leave_request_id)::BIGINT
  AND status = 'assigned'
  AND coverage_date >= sqlc.arg(from_date)::DATE
RETURNING id;

-- ── Substitute coverage ────────────────────────────────────────

-- A day's class periods needing cover: every timetabled period (of the
-- current term, not a break) of a teacher away that day (marked absent, on
-- leave or a half day, or on approved leave), and every period given cover
-- that day, with its cover if any
-- name: ListStaffCoverageDay :many
WITH day_records AS (
    SELECT r.staff_id, r.status
    FROM staff_attendance_records r
    WHERE r.institution_id = sqlc.arg(institution_id)::INT
      AND r.attendance_date = sqlc.arg(coverage_date)::DATE
), day_leave AS (
    -- Every approved leave of the day, per member of staff: a morning and
    -- an afternoon off together are the whole day
    SELECT l.staff_id,
           MIN(l.id)::BIGINT AS id,
           BOOL_AND(l.is_half_day) AS all_half_day,
           COUNT(DISTINCT l.half_day_session) FILTER (WHERE l.is_half_day AND l.half_day_session <> '') AS half_sessions,
           MIN(l.half_day_session) FILTER (WHERE l.is_half_day AND l.half_day_session <> '') AS single_session
    FROM staff_leave_requests l
    WHERE l.institution_id = sqlc.arg(institution_id)::INT
      AND l.status = 'approved'
      AND l.end_date >= sqlc.arg(coverage_date)::DATE
      AND l.start_date <= sqlc.arg(coverage_date)::DATE
    GROUP BY l.staff_id
), away AS (
    -- The day's register row, where there is one, overrides approved leave
    SELECT sp.id AS staff_id, sp.user_id,
           COALESCE(
               dr.status,
               CASE WHEN dl.all_half_day AND dl.half_sessions = 1 THEN 'half_day' ELSE 'on_leave' END
           )::TEXT AS day_status,
           COALESCE(dl.id, 0)::BIGINT AS leave_request_id,
           CASE
               WHEN dl.id IS NULL OR NOT dl.all_half_day OR dl.half_sessions >= 2 THEN ''
               ELSE COALESCE(dl.single_session, '')
           END::TEXT AS leave_session
    FROM staff_profiles sp
    LEFT JOIN day_records dr ON dr.staff_id = sp.id
    LEFT JOIN day_leave dl ON dl.staff_id = sp.id
    WHERE sp.institution_id = sqlc.arg(institution_id)::INT
      AND CASE
          WHEN dr.status IS NOT NULL THEN dr.status IN ('absent', 'on_leave', 'half_day')
          ELSE dl.id IS NOT NULL
      END
)
SELECT ts.id AS slot_id, ts.period_id, p.name AS period_name, p.period_number, p.start_time, p.end_time,
       ts.section_id, c.name AS section_name, ts.course_id, co.name AS course_name, co.code AS course_code,
       ts.room_number, ts.teacher_id AS teacher_user_id, tu.full_name AS teacher_name,
       COALESCE(a.staff_id, cv.absent_staff_id, tsp.id, 0)::BIGINT AS absent_staff_id,
       COALESCE(a.day_status, '')::TEXT AS day_status,
       COALESCE(a.leave_request_id, 0)::BIGINT AS leave_request_id,
       COALESCE(a.leave_session, '')::TEXT AS leave_session,
       COALESCE(cv.id, 0)::BIGINT AS coverage_id,
       COALESCE(cv.substitute_staff_id, 0)::BIGINT AS substitute_staff_id,
       COALESCE(su.full_name, '')::TEXT AS substitute_name,
       COALESCE(cv.status, '')::TEXT AS coverage_status,
       COALESCE(cv.note, '')::TEXT AS coverage_note,
       cv.updated_at AS coverage_updated_at
FROM timetable_slots ts
JOIN academic_terms t ON t.id = ts.academic_term_id AND t.institution_id = ts.institution_id AND t.is_current
JOIN timetable_periods p ON p.id = ts.period_id AND p.institution_id = ts.institution_id AND NOT p.is_break
JOIN classes c ON c.id = ts.section_id
JOIN courses co ON co.id = ts.course_id
JOIN users tu ON tu.id = ts.teacher_id
LEFT JOIN staff_profiles tsp ON tsp.user_id = ts.teacher_id AND tsp.institution_id = ts.institution_id
LEFT JOIN away a ON a.user_id = ts.teacher_id
LEFT JOIN staff_substitute_coverages cv
       ON cv.institution_id = ts.institution_id AND cv.coverage_date = sqlc.arg(coverage_date)::DATE
      AND cv.timetable_slot_id = ts.id
LEFT JOIN staff_profiles ssp ON ssp.id = cv.substitute_staff_id AND ssp.institution_id = cv.institution_id
LEFT JOIN users su ON su.id = ssp.user_id
WHERE ts.institution_id = sqlc.arg(institution_id)::INT
  AND ts.day_of_week = EXTRACT(ISODOW FROM sqlc.arg(coverage_date)::DATE)::SMALLINT
  AND (a.staff_id IS NOT NULL OR cv.id IS NOT NULL)
ORDER BY p.start_time ASC, p.period_number ASC, c.name ASC, ts.id ASC
LIMIT 2000;

-- One class period, as cover is assigned for it
-- name: GetStaffCoverageSlot :one
SELECT ts.id, ts.academic_term_id, t.is_current, ts.section_id, c.name AS section_name, ts.day_of_week,
       ts.period_id, p.name AS period_name, p.start_time, p.end_time, p.is_break,
       ts.course_id, co.name AS course_name, ts.room_number, ts.teacher_id AS teacher_user_id,
       tu.full_name AS teacher_name, COALESCE(tsp.id, 0)::BIGINT AS teacher_staff_id
FROM timetable_slots ts
JOIN academic_terms t ON t.id = ts.academic_term_id AND t.institution_id = ts.institution_id
JOIN timetable_periods p ON p.id = ts.period_id AND p.institution_id = ts.institution_id
JOIN classes c ON c.id = ts.section_id
JOIN courses co ON co.id = ts.course_id
JOIN users tu ON tu.id = ts.teacher_id
LEFT JOIN staff_profiles tsp ON tsp.user_id = ts.teacher_id AND tsp.institution_id = ts.institution_id
WHERE ts.id = sqlc.arg(id)::BIGINT AND ts.institution_id = sqlc.arg(institution_id)::INT;

-- Whether a member of staff is away on a day, and by which approved leave
-- name: GetStaffDayAbsence :one
SELECT COALESCE((
           SELECT r.status FROM staff_attendance_records r
           WHERE r.institution_id = sqlc.arg(institution_id)::INT AND r.staff_id = sqlc.arg(staff_id)::BIGINT
             AND r.attendance_date = sqlc.arg(on_date)::DATE
       ), '')::TEXT AS day_status,
       COALESCE((
           SELECT l.id FROM staff_leave_requests l
           WHERE l.institution_id = sqlc.arg(institution_id)::INT AND l.staff_id = sqlc.arg(staff_id)::BIGINT
             AND l.status = 'approved' AND l.start_date <= sqlc.arg(on_date)::DATE AND l.end_date >= sqlc.arg(on_date)::DATE
           ORDER BY l.id LIMIT 1
       ), 0)::BIGINT AS leave_request_id;

-- Why a member of staff cannot take a class period: teaching one of their
-- own then, away that day, or covering another class then
-- name: CheckStaffSubstituteClash :one
SELECT EXISTS (
           SELECT 1 FROM timetable_slots ts
           WHERE ts.institution_id = sqlc.arg(institution_id)::INT
             AND ts.academic_term_id = sqlc.arg(academic_term_id)::INT
             AND ts.day_of_week = sqlc.arg(day_of_week)::SMALLINT
             AND ts.period_id = sqlc.arg(period_id)::INT
             AND ts.teacher_id = sqlc.arg(user_id)::BIGINT
       ) AS scheduled,
       -- The day's register row, where there is one, overrides approved leave
       COALESCE(
           (SELECT r.status IN ('absent', 'on_leave')
            FROM staff_attendance_records r
            WHERE r.institution_id = sqlc.arg(institution_id)::INT
              AND r.staff_id = sqlc.arg(staff_id)::BIGINT
              AND r.attendance_date = sqlc.arg(on_date)::DATE),
           EXISTS (
               SELECT 1 FROM staff_leave_requests l
               WHERE l.institution_id = sqlc.arg(institution_id)::INT
                 AND l.staff_id = sqlc.arg(staff_id)::BIGINT
                 AND l.status = 'approved' AND NOT l.is_half_day
                 AND l.start_date <= sqlc.arg(on_date)::DATE AND l.end_date >= sqlc.arg(on_date)::DATE
           )
       )::BOOLEAN AS away,
       EXISTS (
           SELECT 1 FROM staff_substitute_coverages cv
           WHERE cv.institution_id = sqlc.arg(institution_id)::INT AND cv.coverage_date = sqlc.arg(on_date)::DATE
             AND cv.period_id = sqlc.arg(period_id)::INT AND cv.substitute_staff_id = sqlc.arg(staff_id)::BIGINT
             AND cv.status <> 'cancelled' AND cv.timetable_slot_id <> sqlc.arg(slot_id)::BIGINT
       ) AS covering;

-- Who could take a class period: active teaching staff (timetabled or
-- assigned a course this term) not teaching then, not away that day, and
-- not covering another class then; who teaches the subject first, then
-- the course's department, then the fewest duties this month, then by name
-- name: ListStaffSubstituteCandidates :many
WITH term AS (
    SELECT t.id FROM academic_terms t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.is_current
    ORDER BY t.id DESC LIMIT 1
), teaching AS (
    SELECT ts.teacher_id AS user_id FROM timetable_slots ts
    WHERE ts.institution_id = sqlc.arg(institution_id)::INT AND ts.academic_term_id = (SELECT id FROM term)
    UNION
    SELECT ca.teacher_id FROM course_assignments ca
    WHERE ca.institution_id = sqlc.arg(institution_id)::INT AND ca.academic_term_id = (SELECT id FROM term)
      AND ca.status = 'active'
), subject AS (
    SELECT ts.teacher_id AS user_id FROM timetable_slots ts
    WHERE ts.institution_id = sqlc.arg(institution_id)::INT AND ts.academic_term_id = (SELECT id FROM term)
      AND ts.course_id = sqlc.arg(course_id)::INT
    UNION
    SELECT ca.teacher_id FROM course_assignments ca
    WHERE ca.institution_id = sqlc.arg(institution_id)::INT AND ca.academic_term_id = (SELECT id FROM term)
      AND ca.course_id = sqlc.arg(course_id)::INT AND ca.status = 'active'
), busy AS (
    SELECT ts.teacher_id AS user_id FROM timetable_slots ts
    WHERE ts.institution_id = sqlc.arg(institution_id)::INT AND ts.academic_term_id = (SELECT id FROM term)
      AND ts.day_of_week = sqlc.arg(day_of_week)::SMALLINT AND ts.period_id = sqlc.arg(period_id)::INT
), away AS (
    -- The day's register row, where there is one, overrides approved leave:
    -- a day on leave marked present again makes them free to cover
    SELECT sp2.id AS staff_id
    FROM staff_profiles sp2
    LEFT JOIN staff_attendance_records r
           ON r.institution_id = sp2.institution_id AND r.staff_id = sp2.id
          AND r.attendance_date = sqlc.arg(on_date)::DATE
    WHERE sp2.institution_id = sqlc.arg(institution_id)::INT
      AND CASE
          WHEN r.status IS NOT NULL THEN r.status IN ('absent', 'on_leave')
          ELSE EXISTS (
              SELECT 1 FROM staff_leave_requests l
              WHERE l.institution_id = sp2.institution_id AND l.staff_id = sp2.id
                AND l.status = 'approved' AND NOT l.is_half_day
                AND l.end_date >= sqlc.arg(on_date)::DATE AND l.start_date <= sqlc.arg(on_date)::DATE
          )
      END
), covering AS (
    SELECT cv.substitute_staff_id AS staff_id FROM staff_substitute_coverages cv
    WHERE cv.institution_id = sqlc.arg(institution_id)::INT AND cv.coverage_date = sqlc.arg(on_date)::DATE
      AND cv.period_id = sqlc.arg(period_id)::INT AND cv.status <> 'cancelled'
), month_load AS (
    SELECT cv.substitute_staff_id AS staff_id, COUNT(*)::INT AS duties FROM staff_substitute_coverages cv
    WHERE cv.institution_id = sqlc.arg(institution_id)::INT
      AND cv.coverage_date >= sqlc.arg(month_start)::DATE AND cv.coverage_date < sqlc.arg(month_end)::DATE
      AND cv.status <> 'cancelled'
    GROUP BY cv.substitute_staff_id
), day_load AS (
    SELECT ts.teacher_id AS user_id, COUNT(*)::INT AS periods FROM timetable_slots ts
    WHERE ts.institution_id = sqlc.arg(institution_id)::INT AND ts.academic_term_id = (SELECT id FROM term)
      AND ts.day_of_week = sqlc.arg(day_of_week)::SMALLINT
    GROUP BY ts.teacher_id
)
SELECT sp.id AS staff_id, sp.user_id, u.full_name, sp.employee_id, sp.designation, sp.department_id,
       COALESCE(d.name, '')::TEXT AS department_name,
       (CASE
            WHEN EXISTS (SELECT 1 FROM subject s WHERE s.user_id = sp.user_id) THEN 2
            WHEN sp.department_id IS NOT NULL AND sp.department_id = (
                SELECT co.department_id FROM courses co
                WHERE co.id = sqlc.arg(course_id)::INT AND co.institution_id = sqlc.arg(institution_id)::INT
            ) THEN 1
            ELSE 0
        END)::INT AS match_rank,
       COALESCE(ml.duties, 0)::INT AS month_duties,
       COALESCE(dl.periods, 0)::INT AS periods_that_day
FROM staff_profiles sp
JOIN users u ON u.id = sp.user_id AND u.institution_id = sp.institution_id AND u.status = 'active'
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
LEFT JOIN month_load ml ON ml.staff_id = sp.id
LEFT JOIN day_load dl ON dl.user_id = sp.user_id
WHERE sp.institution_id = sqlc.arg(institution_id)::INT
  AND sp.status = 'active'
  AND sp.id <> sqlc.arg(exclude_staff_id)::BIGINT
  AND sp.user_id IN (SELECT tg.user_id FROM teaching tg)
  AND sp.user_id NOT IN (SELECT b.user_id FROM busy b)
  AND sp.id NOT IN (SELECT aw.staff_id FROM away aw)
  AND sp.id NOT IN (SELECT cg.staff_id FROM covering cg)
ORDER BY match_rank DESC, month_duties ASC, u.full_name ASC, sp.id ASC
LIMIT sqlc.arg(page_limit)::INT;

-- name: GetStaffCoverageBySlotForUpdate :one
SELECT cv.id, cv.substitute_staff_id, cv.status, cv.note
FROM staff_substitute_coverages cv
WHERE cv.institution_id = sqlc.arg(institution_id)::INT
  AND cv.coverage_date = sqlc.arg(coverage_date)::DATE
  AND cv.timetable_slot_id = sqlc.arg(timetable_slot_id)::BIGINT
FOR UPDATE;

-- name: InsertStaffCoverage :one
INSERT INTO staff_substitute_coverages (
    institution_id, coverage_date, timetable_slot_id, period_id, absent_staff_id, substitute_staff_id,
    leave_request_id, status, note, assigned_by_user_id
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(coverage_date)::DATE, sqlc.arg(timetable_slot_id)::BIGINT,
    sqlc.arg(period_id)::INT, sqlc.arg(absent_staff_id)::BIGINT, sqlc.arg(substitute_staff_id)::BIGINT,
    sqlc.narg(leave_request_id)::BIGINT, 'assigned', sqlc.arg(note)::TEXT, sqlc.arg(assigned_by_user_id)::BIGINT
)
RETURNING id;

-- Another substitute (or the same again) for a period whose cover was
-- assigned or cancelled
-- name: ReassignStaffCoverage :exec
UPDATE staff_substitute_coverages
SET period_id = sqlc.arg(period_id)::INT,
    absent_staff_id = sqlc.arg(absent_staff_id)::BIGINT,
    substitute_staff_id = sqlc.arg(substitute_staff_id)::BIGINT,
    leave_request_id = sqlc.narg(leave_request_id)::BIGINT,
    status = 'assigned',
    note = sqlc.arg(note)::TEXT,
    assigned_by_user_id = sqlc.arg(assigned_by_user_id)::BIGINT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: GetStaffCoverageForUpdate :one
SELECT cv.id, cv.coverage_date, cv.status, cv.note, cv.substitute_staff_id, cv.absent_staff_id
FROM staff_substitute_coverages cv
WHERE cv.id = sqlc.arg(id)::BIGINT AND cv.institution_id = sqlc.arg(institution_id)::INT
FOR UPDATE;

-- name: SetStaffCoverageStatus :exec
UPDATE staff_substitute_coverages
SET status = sqlc.arg(status)::TEXT, note = sqlc.arg(note)::TEXT, updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- A cover as its substitute is told of it, and as every write returns it
-- name: GetStaffCoverage :one
SELECT cv.id, cv.coverage_date, cv.status, cv.note, cv.timetable_slot_id, cv.period_id,
       p.name AS period_name, p.period_number, p.start_time, p.end_time,
       ts.section_id, c.name AS section_name, ts.course_id, co.name AS course_name, ts.room_number,
       cv.absent_staff_id, au.full_name AS absent_name,
       cv.substitute_staff_id, ssp.user_id AS substitute_user_id, su.full_name AS substitute_name,
       COALESCE(cv.leave_request_id, 0)::BIGINT AS leave_request_id,
       COALESCE(bu.full_name, '')::TEXT AS assigned_by_name, cv.created_at, cv.updated_at
FROM staff_substitute_coverages cv
JOIN timetable_slots ts ON ts.id = cv.timetable_slot_id AND ts.institution_id = cv.institution_id
JOIN timetable_periods p ON p.id = cv.period_id AND p.institution_id = cv.institution_id
JOIN classes c ON c.id = ts.section_id
JOIN courses co ON co.id = ts.course_id
JOIN staff_profiles asp ON asp.id = cv.absent_staff_id AND asp.institution_id = cv.institution_id
JOIN users au ON au.id = asp.user_id
JOIN staff_profiles ssp ON ssp.id = cv.substitute_staff_id AND ssp.institution_id = cv.institution_id
JOIN users su ON su.id = ssp.user_id
LEFT JOIN users bu ON bu.id = cv.assigned_by_user_id
WHERE cv.id = sqlc.arg(id)::BIGINT AND cv.institution_id = sqlc.arg(institution_id)::INT;

-- A substitute's own duties, latest day first (cancelled ones left out)
-- name: ListMyStaffCoveragesPage :many
SELECT cv.id, cv.coverage_date, cv.status, cv.note, cv.timetable_slot_id, cv.period_id,
       p.name AS period_name, p.period_number, p.start_time, p.end_time,
       ts.section_id, c.name AS section_name, ts.course_id, co.name AS course_name, ts.room_number,
       cv.absent_staff_id, au.full_name AS absent_name
FROM staff_substitute_coverages cv
JOIN timetable_slots ts ON ts.id = cv.timetable_slot_id AND ts.institution_id = cv.institution_id
JOIN timetable_periods p ON p.id = cv.period_id AND p.institution_id = cv.institution_id
JOIN classes c ON c.id = ts.section_id
JOIN courses co ON co.id = ts.course_id
JOIN staff_profiles asp ON asp.id = cv.absent_staff_id AND asp.institution_id = cv.institution_id
JOIN users au ON au.id = asp.user_id
WHERE cv.institution_id = sqlc.arg(institution_id)::INT
  AND cv.substitute_staff_id = sqlc.arg(staff_id)::BIGINT
  AND cv.status <> 'cancelled'
  AND (sqlc.narg(after_date)::DATE IS NULL
       OR (cv.coverage_date, cv.id) < (sqlc.narg(after_date)::DATE, sqlc.arg(after_id)::BIGINT))
ORDER BY cv.coverage_date DESC, cv.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- name: CountUpcomingStaffCoverages :one
SELECT COUNT(*)::INT AS upcoming
FROM staff_substitute_coverages cv
WHERE cv.institution_id = sqlc.arg(institution_id)::INT
  AND cv.substitute_staff_id = sqlc.arg(staff_id)::BIGINT
  AND cv.status = 'assigned'
  AND cv.coverage_date >= sqlc.arg(from_date)::DATE;

-- ── Reports ────────────────────────────────────────────────────

-- Each member of staff's days in a window, counted by status: current staff
-- and anyone with a row in it, by name
-- name: ExportStaffAttendanceSummary :many
SELECT sp.id AS staff_id, sp.employee_id, u.full_name, sp.designation, COALESCE(d.name, '')::TEXT AS department_name,
       sp.status AS staff_status, sp.joining_date,
       COUNT(r.id)::INT AS marked_days,
       -- Over the days working days are counted on: from joining, up to today
       COUNT(r.id) FILTER (
           WHERE r.attendance_date >= GREATEST(sqlc.arg(from_date)::DATE, sp.joining_date)
             AND r.attendance_date <= LEAST(sqlc.arg(to_date)::DATE, sqlc.arg(today_date)::DATE)
             AND EXTRACT(ISODOW FROM r.attendance_date)::INT = ANY (sqlc.arg(work_days)::INT[])
       )::INT AS marked_work_days,
       COUNT(r.id) FILTER (WHERE r.status = 'present')::INT AS present,
       COUNT(r.id) FILTER (WHERE r.status = 'late')::INT AS late,
       COUNT(r.id) FILTER (WHERE r.status = 'absent')::INT AS absent,
       COUNT(r.id) FILTER (WHERE r.status = 'half_day')::INT AS half_day,
       COUNT(r.id) FILTER (WHERE r.status = 'on_leave')::INT AS on_leave,
       COUNT(r.id) FILTER (WHERE r.status = 'holiday')::INT AS holiday,
       COUNT(r.id) FILTER (WHERE r.status = 'on_duty')::INT AS on_duty,
       COALESCE(SUM(r.work_minutes), 0)::BIGINT AS work_minutes
FROM staff_profiles sp
JOIN users u ON u.id = sp.user_id AND u.institution_id = sp.institution_id
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
LEFT JOIN staff_attendance_records r
       ON r.institution_id = sp.institution_id AND r.staff_id = sp.id
      AND r.attendance_date >= sqlc.arg(from_date)::DATE AND r.attendance_date <= sqlc.arg(to_date)::DATE
WHERE sp.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(department_id)::INT IS NULL OR sp.department_id = sqlc.narg(department_id)::INT)
  AND (sqlc.narg(staff_id)::BIGINT IS NULL OR sp.id = sqlc.narg(staff_id)::BIGINT)
GROUP BY sp.id, u.full_name, d.name
HAVING sp.status IN ('active', 'on_leave') OR COUNT(r.id) > 0
ORDER BY u.full_name ASC, sp.id ASC
LIMIT sqlc.arg(page_limit)::INT;

-- Every row of a window, day by day
-- name: ExportStaffAttendanceDaily :many
SELECT r.attendance_date, sp.employee_id, u.full_name, sp.designation, COALESCE(d.name, '')::TEXT AS department_name,
       r.status, r.check_in_at, r.check_out_at, COALESCE(r.work_minutes, -1)::INT AS work_minutes, r.source,
       r.remarks, COALESCE(lt.name, '')::TEXT AS leave_type_name, COALESCE(mu.full_name, '')::TEXT AS marked_by_name
FROM staff_attendance_records r
JOIN staff_profiles sp ON sp.id = r.staff_id AND sp.institution_id = r.institution_id
JOIN users u ON u.id = sp.user_id
LEFT JOIN departments d ON d.id = sp.department_id AND d.institution_id = sp.institution_id
LEFT JOIN staff_leave_requests l ON l.id = r.leave_request_id AND l.institution_id = r.institution_id
LEFT JOIN staff_leave_types lt ON lt.id = l.leave_type_id AND lt.institution_id = l.institution_id
LEFT JOIN users mu ON mu.id = r.marked_by_user_id
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  AND r.attendance_date >= sqlc.arg(from_date)::DATE AND r.attendance_date <= sqlc.arg(to_date)::DATE
  AND (sqlc.narg(department_id)::INT IS NULL OR sp.department_id = sqlc.narg(department_id)::INT)
  AND (sqlc.narg(staff_id)::BIGINT IS NULL OR sp.id = sqlc.narg(staff_id)::BIGINT)
ORDER BY r.attendance_date ASC, u.full_name ASC, r.id ASC
LIMIT sqlc.arg(page_limit)::INT;
