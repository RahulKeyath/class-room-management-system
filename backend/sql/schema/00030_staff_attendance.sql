-- +goose Up

-- Staff attendance, leave and substitute coverage (package staffattendance,
-- page /staff-attendance).
--
-- Nothing is written ahead of time: no cron fills a register with "present"
-- or "unmarked" rows for every member of staff of every institution. A
-- staff_attendance_records row exists only once someone marks the day on
-- the register, the member of staff checks in themselves, or an approved
-- leave covers it; a day's register is staff_profiles left-joined to that
-- day's rows, read on demand.
--
-- An institution's policy is one row, written the first time it is changed:
-- until then the defaults below apply (staffattendance.DefaultPolicy).
--
-- Every child row carries its parent's institution, and the composite keys
-- (id, institution_id) refuse a row hung off another institution's parent
-- even where row-level security is bypassed.

-- The composite keys the new tables reference
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'uq_staff_profiles_id_institution') THEN
        ALTER TABLE staff_profiles
            ADD CONSTRAINT uq_staff_profiles_id_institution UNIQUE (id, institution_id);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'uq_timetable_slots_id_institution') THEN
        ALTER TABLE timetable_slots
            ADD CONSTRAINT uq_timetable_slots_id_institution UNIQUE (id, institution_id);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'uq_timetable_periods_id_institution') THEN
        ALTER TABLE timetable_periods
            ADD CONSTRAINT uq_timetable_periods_id_institution UNIQUE (id, institution_id);
    END IF;
END $$;
-- +goose StatementEnd

-- One institution's working week and check-in rules
CREATE TABLE IF NOT EXISTS staff_attendance_policies (
    institution_id     INTEGER PRIMARY KEY REFERENCES institutions(id) ON DELETE CASCADE,
    -- ISO weekdays, 1 = Monday .. 7 = Sunday
    work_days          SMALLINT[] NOT NULL DEFAULT ARRAY[1,2,3,4,5]::SMALLINT[],
    work_start_time    TIME NOT NULL DEFAULT '08:30',
    late_grace_minutes INTEGER NOT NULL DEFAULT 15 CHECK (late_grace_minutes BETWEEN 0 AND 240),
    half_day_minutes   INTEGER NOT NULL DEFAULT 240 CHECK (half_day_minutes BETWEEN 30 AND 720),
    allow_self_checkin BOOLEAN NOT NULL DEFAULT FALSE,
    updated_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_staff_attendance_policies_work_days CHECK (
        cardinality(work_days) BETWEEN 1 AND 7
        AND work_days <@ ARRAY[1,2,3,4,5,6,7]::SMALLINT[]
    )
);

-- The kinds of leave an institution grants, and how many days a year of each
CREATE TABLE IF NOT EXISTS staff_leave_types (
    id              BIGSERIAL PRIMARY KEY,
    institution_id  INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    code            VARCHAR(32) NOT NULL,
    name            VARCHAR(80) NOT NULL,
    -- Working days a year; 0 is no annual cap
    annual_quota    NUMERIC(5,1) NOT NULL DEFAULT 12.0 CHECK (annual_quota >= 0 AND annual_quota <= 365),
    is_paid         BOOLEAN NOT NULL DEFAULT TRUE,
    requires_reason BOOLEAN NOT NULL DEFAULT TRUE,
    status          VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_staff_leave_types_code UNIQUE (institution_id, code),
    CONSTRAINT uq_staff_leave_types_id_institution UNIQUE (id, institution_id)
);
CREATE INDEX IF NOT EXISTS idx_staff_leave_types_lookup
    ON staff_leave_types (institution_id, status, id);

-- Leave applied for, and what became of it. Created before the register,
-- whose leave rows name the approved request they came from.
--
-- Keys into staff_profiles are checked at commit (DEFERRABLE): deleting an
-- account both deletes its staff profile (and this row with it) and nulls
-- the account columns of the same row, and an immediate check of the nulled
-- row, run between the two, would find its staff profile already gone.
CREATE TABLE IF NOT EXISTS staff_leave_requests (
    id                  BIGSERIAL PRIMARY KEY,
    institution_id      INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    staff_id            BIGINT NOT NULL,
    leave_type_id       BIGINT NOT NULL,
    start_date          DATE NOT NULL,
    end_date            DATE NOT NULL CHECK (end_date >= start_date),
    is_half_day         BOOLEAN NOT NULL DEFAULT FALSE,
    half_day_session    VARCHAR(16) NOT NULL DEFAULT '' CHECK (half_day_session IN ('', 'morning', 'afternoon')),
    -- Working days the leave takes, computed by the API from the policy
    days_count          NUMERIC(5,1) NOT NULL CHECK (days_count > 0 AND days_count <= 365),
    reason              TEXT NOT NULL DEFAULT '',
    status              VARCHAR(20) NOT NULL DEFAULT 'pending'
                            CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    reviewed_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at         TIMESTAMPTZ,
    review_note         VARCHAR(300) NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- A half day is one day and one session of it
    CONSTRAINT chk_staff_leave_requests_half_day CHECK (
        NOT is_half_day OR (start_date = end_date AND half_day_session <> '')
    ),
    CONSTRAINT chk_staff_leave_requests_session CHECK (is_half_day OR half_day_session = ''),
    CONSTRAINT uq_staff_leave_requests_id_institution UNIQUE (id, institution_id),
    CONSTRAINT fk_staff_leave_requests_staff FOREIGN KEY (staff_id, institution_id)
        REFERENCES staff_profiles (id, institution_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT fk_staff_leave_requests_type FOREIGN KEY (leave_type_id, institution_id)
        REFERENCES staff_leave_types (id, institution_id) ON DELETE RESTRICT
);
-- The approval queue, newest first, by status
CREATE INDEX IF NOT EXISTS idx_staff_leave_requests_queue
    ON staff_leave_requests (institution_id, status, created_at DESC, id DESC);
-- One member of staff's leave
CREATE INDEX IF NOT EXISTS idx_staff_leave_requests_staff
    ON staff_leave_requests (institution_id, staff_id, start_date DESC, id DESC);
-- Overlaps and balances: only live requests count
CREATE INDEX IF NOT EXISTS idx_staff_leave_requests_overlap
    ON staff_leave_requests (institution_id, staff_id, start_date, end_date)
    WHERE status IN ('pending', 'approved');
-- The newest queue, all statuses together
CREATE INDEX IF NOT EXISTS idx_staff_leave_requests_recent
    ON staff_leave_requests (institution_id, created_at DESC, id DESC);
-- Who is away on a day: approved leave not yet over by then (cover, candidates)
CREATE INDEX IF NOT EXISTS idx_staff_leave_requests_approved_end
    ON staff_leave_requests (institution_id, end_date, start_date) WHERE status = 'approved';

-- One member of staff's day: sparse, written only when something happened
CREATE TABLE IF NOT EXISTS staff_attendance_records (
    id                BIGSERIAL PRIMARY KEY,
    institution_id    INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    staff_id          BIGINT NOT NULL,
    attendance_date   DATE NOT NULL,
    status            VARCHAR(20) NOT NULL
                          CHECK (status IN ('present', 'absent', 'late', 'half_day', 'on_leave', 'holiday', 'on_duty')),
    check_in_at       TIMESTAMPTZ,
    check_out_at      TIMESTAMPTZ,
    work_minutes      INTEGER CHECK (work_minutes IS NULL OR work_minutes >= 0),
    source            VARCHAR(20) NOT NULL DEFAULT 'register'
                          CHECK (source IN ('register', 'self_checkin', 'leave_approval')),
    leave_request_id  BIGINT,
    remarks           VARCHAR(300) NOT NULL DEFAULT '',
    marked_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_staff_attendance_records_times CHECK (
        check_out_at IS NULL OR (check_in_at IS NOT NULL AND check_out_at >= check_in_at)
    ),
    CONSTRAINT uq_staff_attendance_records_day UNIQUE (institution_id, staff_id, attendance_date),
    -- Deferred for the reason staff_leave_requests' is
    CONSTRAINT fk_staff_attendance_records_staff FOREIGN KEY (staff_id, institution_id)
        REFERENCES staff_profiles (id, institution_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    -- Only the request is nulled: the row keeps its institution
    CONSTRAINT fk_staff_attendance_records_leave FOREIGN KEY (leave_request_id, institution_id)
        REFERENCES staff_leave_requests (id, institution_id) ON DELETE SET NULL (leave_request_id)
        DEFERRABLE INITIALLY DEFERRED
);
-- A day's register, by status
CREATE INDEX IF NOT EXISTS idx_staff_att_daily
    ON staff_attendance_records (institution_id, attendance_date, status, staff_id);
-- One member of staff's history
CREATE INDEX IF NOT EXISTS idx_staff_att_staff_history
    ON staff_attendance_records (institution_id, staff_id, attendance_date DESC);
-- The days an approved leave wrote, to take back when it is cancelled
CREATE INDEX IF NOT EXISTS idx_staff_att_leave_ref
    ON staff_attendance_records (institution_id, leave_request_id) WHERE leave_request_id IS NOT NULL;

-- A colleague taking an absent teacher's class for one period of one day
CREATE TABLE IF NOT EXISTS staff_substitute_coverages (
    id                  BIGSERIAL PRIMARY KEY,
    institution_id      INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    coverage_date       DATE NOT NULL,
    timetable_slot_id   BIGINT NOT NULL,
    period_id           INTEGER NOT NULL,
    absent_staff_id     BIGINT NOT NULL,
    substitute_staff_id BIGINT NOT NULL,
    leave_request_id    BIGINT,
    status              VARCHAR(20) NOT NULL DEFAULT 'assigned'
                            CHECK (status IN ('assigned', 'completed', 'cancelled')),
    note                VARCHAR(300) NOT NULL DEFAULT '',
    assigned_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_staff_substitute_coverages_people CHECK (absent_staff_id <> substitute_staff_id),
    -- One cover per class period a day
    CONSTRAINT uq_staff_substitute_coverages_slot UNIQUE (institution_id, coverage_date, timetable_slot_id),
    -- Deferred for the reason staff_leave_requests' is (a timetable slot
    -- also goes with its teacher's account)
    CONSTRAINT fk_staff_sub_slot FOREIGN KEY (timetable_slot_id, institution_id)
        REFERENCES timetable_slots (id, institution_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT fk_staff_sub_period FOREIGN KEY (period_id, institution_id)
        REFERENCES timetable_periods (id, institution_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT fk_staff_sub_absent FOREIGN KEY (absent_staff_id, institution_id)
        REFERENCES staff_profiles (id, institution_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT fk_staff_sub_substitute FOREIGN KEY (substitute_staff_id, institution_id)
        REFERENCES staff_profiles (id, institution_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT fk_staff_sub_leave FOREIGN KEY (leave_request_id, institution_id)
        REFERENCES staff_leave_requests (id, institution_id) ON DELETE SET NULL (leave_request_id)
        DEFERRABLE INITIALLY DEFERRED
);
-- A substitute is in one class a period: never double-booked
CREATE UNIQUE INDEX IF NOT EXISTS uq_staff_sub_period
    ON staff_substitute_coverages (institution_id, coverage_date, period_id, substitute_staff_id)
    WHERE status <> 'cancelled';
-- A day's cover roster
CREATE INDEX IF NOT EXISTS idx_staff_sub_date
    ON staff_substitute_coverages (institution_id, coverage_date, status);
-- A substitute's duties, and their load
CREATE INDEX IF NOT EXISTS idx_staff_sub_substitute
    ON staff_substitute_coverages (institution_id, substitute_staff_id, coverage_date DESC);
-- The cover an approved leave needed, to release when it is cancelled
CREATE INDEX IF NOT EXISTS idx_staff_sub_leave_ref
    ON staff_substitute_coverages (institution_id, leave_request_id) WHERE leave_request_id IS NOT NULL;

-- Each institution sees its own rows only (as migration 00013), and the API's
-- role reads and writes them. staff_attendance_policies is keyed by its
-- institution and has no sequence.
-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'staff_attendance_policies', 'staff_leave_types', 'staff_leave_requests',
        'staff_attendance_records', 'staff_substitute_coverages'
    ] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', t);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I
                USING (app_rls_bypass() OR institution_id = app_current_institution_id())
                WITH CHECK (app_rls_bypass() OR institution_id = app_current_institution_id())',
            t);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
            EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO crm_app', t);
            IF to_regclass(t || '_id_seq') IS NOT NULL THEN
                EXECUTE format('GRANT USAGE, SELECT ON SEQUENCE %I TO crm_app', t || '_id_seq');
            END IF;
        END IF;
    END LOOP;
END $$;
-- +goose StatementEnd

-- Every institution starts with the standard leave types (as
-- staffattendance.DefaultLeaveTypes gives a newly registered one)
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
ON CONFLICT (institution_id, code) DO NOTHING;

-- The permissions (rbac.Catalog; startup seeding upserts the same rows)
INSERT INTO permissions (id, name, description, category) VALUES
    ('staff_attendance.self', 'My Staff Attendance & Leave', 'View your own staff attendance log, check in and out when the institution allows it, apply for and cancel your own leave, and see the substitute duties assigned to you.', 'Staff Attendance'),
    ('staff_attendance.view', 'View Staff Attendance', 'Inspect daily staff registers, attendance trends, leave requests and substitute coverage rosters.', 'Staff Attendance'),
    ('staff_attendance.mark', 'Mark Staff Attendance & Coverages', 'Mark and update the daily staff attendance register, and assign substitute teachers to uncovered classes.', 'Staff Attendance'),
    ('staff_attendance.manage', 'Manage Staff Leaves & Policies', 'Approve and reject leave requests, configure work hours, grace periods and self check-in, manage leave types, and override any register or coverage entry.', 'Staff Attendance'),
    ('staff_attendance.export', 'Export Staff Attendance Reports', 'Download CSV staff attendance summaries.', 'Staff Attendance')
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category;

-- The standard roles get them as freshly registered institutions' do
-- (role.DefaultInitialRoles); custom roles are left as their institution set
-- them. Learners and guardians get none.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, g.permission_id
FROM roles r
JOIN (VALUES
    ('admin', 'staff_attendance.self'),
    ('admin', 'staff_attendance.view'),
    ('admin', 'staff_attendance.mark'),
    ('admin', 'staff_attendance.manage'),
    ('admin', 'staff_attendance.export'),
    ('teacher', 'staff_attendance.self'),
    ('staff', 'staff_attendance.self'),
    ('staff', 'staff_attendance.view'),
    ('staff', 'staff_attendance.mark'),
    ('staff', 'staff_attendance.export'),
    ('exam_coordinator', 'staff_attendance.self')
) AS g(slug, permission_id) ON g.slug = r.slug
ON CONFLICT DO NOTHING;

-- +goose Down

-- Alerts raised for leave and cover lead nowhere once the page is gone
UPDATE announcements
SET status = 'archived'
WHERE dedupe_key LIKE 'staff\_leave\_%' OR dedupe_key LIKE 'staff\_sub\_%';

-- Every grant of them goes too (role_permissions cascades)
DELETE FROM permissions WHERE id IN (
    'staff_attendance.self', 'staff_attendance.view', 'staff_attendance.mark',
    'staff_attendance.manage', 'staff_attendance.export'
);

DROP TABLE IF EXISTS staff_substitute_coverages;
DROP TABLE IF EXISTS staff_attendance_records;
DROP TABLE IF EXISTS staff_leave_requests;
DROP TABLE IF EXISTS staff_leave_types;
DROP TABLE IF EXISTS staff_attendance_policies;

ALTER TABLE timetable_periods DROP CONSTRAINT IF EXISTS uq_timetable_periods_id_institution;
ALTER TABLE timetable_slots DROP CONSTRAINT IF EXISTS uq_timetable_slots_id_institution;
ALTER TABLE staff_profiles DROP CONSTRAINT IF EXISTS uq_staff_profiles_id_institution;
