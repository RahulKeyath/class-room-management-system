-- ============================================================
-- scheduling.sql — sqlc queries for tests, exams, events and venues
-- ============================================================
--
-- Who a booking is for is worked out when an account reads, never stored
-- per person (as announcements). The three reads that need it (an account's
-- own schedule, whether it may see one booking, and its exam figures) share
-- these blocks, copied verbatim between their markers; scheduling_test.go
-- fails if the copies drift apart.
--
--   schedule_actor_scope: the signed-in account, resolved once: its role,
--     its own active student record (the grades and sections it is placed or
--     enrolled in) and its active wards' (optionally one ward alone).
--   schedule_candidates: the ids of the bookings that may concern it, each
--     arm an index range: school-wide bookings, its duties, its own
--     bookings, and those addressed to it by a selector, cut to the window.
--   schedule_eligibility: the exact rule, recipient group included, for one
--     row. Drafts are never anyone's schedule.
--   schedule_event_columns: a booking as every list and detail returns it,
--     so their rows convert into one another.
--
-- A booking lasts at most 14 days (chk_scheduled_events_window), so those
-- overlapping a window [from, to) start after from - 14 days and before to:
-- a bounded range of (institution_id, starts_at), however long the history.

-- ── Venues ──────────────────────────────────────────────────────

-- An institution's venues by name: active ones unless asked for another
-- status ('' is every status)
-- name: ListVenues :many
SELECT *
FROM venues v
WHERE v.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.arg(status)::TEXT = '' OR v.status = sqlc.arg(status)::TEXT)
  AND (sqlc.arg(venue_type)::TEXT = '' OR v.venue_type = sqlc.arg(venue_type)::TEXT)
  AND (sqlc.arg(search)::TEXT = ''
       OR v.name ILIKE sqlc.arg(search)::TEXT
       OR v.code ILIKE sqlc.arg(search)::TEXT
       OR v.building ILIKE sqlc.arg(search)::TEXT)
ORDER BY v.name, v.id
LIMIT 1000;

-- name: GetVenueByID :one
SELECT *
FROM venues
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- A venue about to be changed, locked until the change commits
-- name: GetVenueForUpdate :one
SELECT *
FROM venues
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
FOR UPDATE;

-- A venue about to be booked: shared, so bookings of it run side by side
-- (the exclusion constraint decides between them) while its deactivation
-- waits for them, and they for it
-- name: GetVenueForBooking :one
SELECT *
FROM venues
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
FOR SHARE;

-- name: CreateVenue :one
INSERT INTO venues (institution_id, name, code, venue_type, building, floor, capacity, notes, status)
VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(name)::TEXT, sqlc.arg(code)::TEXT, sqlc.arg(venue_type)::TEXT,
    sqlc.arg(building)::TEXT, sqlc.arg(floor)::TEXT, sqlc.arg(capacity)::INT, sqlc.arg(notes)::TEXT, 'active'
)
RETURNING *;

-- name: UpdateVenue :one
UPDATE venues
SET name = sqlc.arg(name)::TEXT,
    code = sqlc.arg(code)::TEXT,
    venue_type = sqlc.arg(venue_type)::TEXT,
    building = sqlc.arg(building)::TEXT,
    floor = sqlc.arg(floor)::TEXT,
    capacity = sqlc.arg(capacity)::INT,
    notes = sqlc.arg(notes)::TEXT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
RETURNING *;

-- name: SetVenueStatus :one
UPDATE venues
SET status = sqlc.arg(status)::TEXT, updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
RETURNING *;

-- How many confirmed bookings of a venue have not ended yet
-- name: CountUpcomingVenueBookings :one
SELECT COUNT(*)::BIGINT
FROM scheduled_events e
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.venue_id = sqlc.arg(venue_id)::BIGINT
  AND e.status = 'scheduled'
  AND e.ends_at > NOW();

-- The confirmed bookings overlapping a window, of some venues (none named:
-- every venue), by venue then time
-- name: ListVenueBookingsInWindow :many
SELECT e.id, e.venue_id, e.event_type, e.title, e.status, e.starts_at, e.ends_at
FROM scheduled_events e
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.status IN ('scheduled', 'completed')
  AND (cardinality(sqlc.arg(venue_ids)::BIGINT[]) = 0 OR e.venue_id = ANY (sqlc.arg(venue_ids)::BIGINT[]))
  AND e.starts_at > sqlc.arg(from_at)::TIMESTAMPTZ - INTERVAL '14 days'
  AND e.starts_at < sqlc.arg(to_at)::TIMESTAMPTZ
  AND tstzrange(e.starts_at, e.ends_at, '[)') && tstzrange(sqlc.arg(from_at)::TIMESTAMPTZ, sqlc.arg(to_at)::TIMESTAMPTZ, '[)')
ORDER BY e.venue_id, e.starts_at, e.id
LIMIT sqlc.arg(row_limit)::INT;

-- ── Conflicts and capacity ──────────────────────────────────────

-- The confirmed bookings of a venue a window would collide with
-- name: FindOverlappingVenueEvents :many
SELECT e.id, e.event_type, e.title, e.status, e.starts_at, e.ends_at, v.name AS venue_name
FROM scheduled_events e
JOIN venues v ON v.id = e.venue_id AND v.institution_id = e.institution_id
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.venue_id = sqlc.arg(venue_id)::BIGINT
  AND e.id <> sqlc.arg(exclude_id)::BIGINT
  AND e.status IN ('scheduled', 'completed')
  AND e.starts_at > sqlc.arg(from_at)::TIMESTAMPTZ - INTERVAL '14 days'
  AND e.starts_at < sqlc.arg(to_at)::TIMESTAMPTZ
  AND tstzrange(e.starts_at, e.ends_at, '[)') && tstzrange(sqlc.arg(from_at)::TIMESTAMPTZ, sqlc.arg(to_at)::TIMESTAMPTZ, '[)')
ORDER BY e.starts_at, e.id
LIMIT 20;

-- The confirmed bookings a supervisor already has duty in during a window
-- name: FindOverlappingSupervisorEvents :many
SELECT e.id, e.event_type, e.title, e.status, e.starts_at, e.ends_at, v.name AS venue_name,
       COALESCE(u.full_name, '')::TEXT AS supervisor_name
FROM scheduled_events e
JOIN venues v ON v.id = e.venue_id AND v.institution_id = e.institution_id
LEFT JOIN users u ON u.id = e.supervisor_user_id
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.supervisor_user_id = sqlc.arg(supervisor_user_id)::BIGINT
  AND e.id <> sqlc.arg(exclude_id)::BIGINT
  AND e.status IN ('scheduled', 'completed')
  AND e.starts_at > sqlc.arg(from_at)::TIMESTAMPTZ - INTERVAL '14 days'
  AND e.starts_at < sqlc.arg(to_at)::TIMESTAMPTZ
  AND tstzrange(e.starts_at, e.ends_at, '[)') && tstzrange(sqlc.arg(from_at)::TIMESTAMPTZ, sqlc.arg(to_at)::TIMESTAMPTZ, '[)')
ORDER BY e.starts_at, e.id
LIMIT 20;

-- The confirmed bookings, overlapping a window, that are for the same
-- learners as a booking being written: school-wide ones, and those whose
-- selectors share a grade, section or student with it. A named grade covers
-- its sections and their students; a named section or student, its own
-- grade's grade-wide bookings.
-- name: FindOverlappingAudienceEvents :many
WITH reach AS MATERIALIZED (
    SELECT
        -- Grades the booking reaches: named, and those of its sections and students
        array_remove(
            sqlc.arg(grade_ids)::BIGINT[]
            || ARRAY(SELECT c.grade_id::BIGINT FROM classes c
                     WHERE c.institution_id = sqlc.arg(institution_id)::INT
                       AND c.id = ANY (sqlc.arg(section_ids)::BIGINT[]))
            || ARRAY(SELECT COALESCE(s.grade_id, sc.grade_id)::BIGINT FROM students s
                     LEFT JOIN classes sc ON sc.id = s.section_id
                     WHERE s.institution_id = sqlc.arg(institution_id)::INT
                       AND s.id = ANY (sqlc.arg(student_ids)::BIGINT[])),
            NULL)::BIGINT[] AS grade_ids,
        -- Sections it reaches: named, and its students'
        array_remove(
            sqlc.arg(section_ids)::BIGINT[]
            || ARRAY(SELECT s.section_id FROM students s
                     WHERE s.institution_id = sqlc.arg(institution_id)::INT
                       AND s.id = ANY (sqlc.arg(student_ids)::BIGINT[])),
            NULL)::BIGINT[] AS section_ids
)
SELECT e.id, e.event_type, e.title, e.status, e.starts_at, e.ends_at, v.name AS venue_name
FROM scheduled_events e
JOIN venues v ON v.id = e.venue_id AND v.institution_id = e.institution_id
CROSS JOIN reach r
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.id <> sqlc.arg(exclude_id)::BIGINT
  AND e.status IN ('scheduled', 'completed')
  AND e.audience_type <> 'roles'
  AND e.starts_at > sqlc.arg(from_at)::TIMESTAMPTZ - INTERVAL '14 days'
  AND e.starts_at < sqlc.arg(to_at)::TIMESTAMPTZ
  AND tstzrange(e.starts_at, e.ends_at, '[)') && tstzrange(sqlc.arg(from_at)::TIMESTAMPTZ, sqlc.arg(to_at)::TIMESTAMPTZ, '[)')
  AND (
      sqlc.arg(whole_school)::BOOLEAN
      OR e.audience_type = 'school'
      OR EXISTS (
          SELECT 1
          FROM scheduled_event_targets t
          LEFT JOIN classes tc ON t.target_type = 'section' AND tc.id = t.target_id
          LEFT JOIN students ts ON t.target_type = 'student' AND ts.id = t.target_id
          LEFT JOIN classes tsc ON tsc.id = ts.section_id
          WHERE t.event_id = e.id AND t.institution_id = e.institution_id
            AND (
                (t.target_type = 'grade' AND t.target_id = ANY (r.grade_ids))
                OR (t.target_type = 'section'
                    AND (t.target_id = ANY (r.section_ids)
                         OR tc.grade_id::BIGINT = ANY (sqlc.arg(grade_ids)::BIGINT[])))
                OR (t.target_type = 'student'
                    AND (t.target_id = ANY (sqlc.arg(student_ids)::BIGINT[])
                         OR ts.section_id = ANY (r.section_ids)
                         OR COALESCE(ts.grade_id, tsc.grade_id)::BIGINT = ANY (sqlc.arg(grade_ids)::BIGINT[])))
            )
      )
  )
ORDER BY e.starts_at, e.id
LIMIT 20;

-- The sections a booking's learners sit in: named, of its named grades in
-- the term, and its students' (placed or enrolled)
-- name: ResolveAudienceSections :many
SELECT DISTINCT c.id
FROM classes c
WHERE c.institution_id = sqlc.arg(institution_id)::INT
  AND c.status = 'active'
  AND (
      c.id = ANY (sqlc.arg(section_ids)::BIGINT[])
      OR (c.grade_id::BIGINT = ANY (sqlc.arg(grade_ids)::BIGINT[])
          AND (sqlc.narg(academic_term_id)::INT IS NULL OR c.academic_term_id = sqlc.narg(academic_term_id)::INT))
      OR EXISTS (SELECT 1 FROM students s
                 WHERE s.institution_id = c.institution_id
                   AND s.id = ANY (sqlc.arg(student_ids)::BIGINT[])
                   AND (s.section_id = c.id
                        OR EXISTS (SELECT 1 FROM class_enrolments ce WHERE ce.class_id = c.id AND ce.student_id = s.user_id)))
  )
ORDER BY c.id
LIMIT 500;

-- The timetable's classes a booking's local day and times run into: those
-- held in its venue (by room code or name), of its learners' sections, or
-- taught by its supervisor. all_sections takes every section (a school-wide
-- booking).
-- name: FindTimetableSlotOverlaps :many
SELECT
    ts.id, ts.day_of_week, p.name AS period_name, p.start_time, p.end_time, ts.room_number,
    ts.section_id, cl.name AS section_name, co.name AS course_name, ts.teacher_id,
    COALESCE(u.full_name, '')::TEXT AS teacher_name,
    (UPPER(BTRIM(ts.room_number)) = ANY (sqlc.arg(room_codes)::TEXT[]))::BOOLEAN AS room_match,
    (sqlc.arg(all_sections)::BOOLEAN OR ts.section_id = ANY (sqlc.arg(section_ids)::BIGINT[]))::BOOLEAN AS section_match,
    COALESCE(ts.teacher_id = sqlc.narg(teacher_id)::BIGINT, FALSE)::BOOLEAN AS teacher_match
FROM timetable_slots ts
JOIN timetable_periods p ON p.id = ts.period_id
JOIN classes cl ON cl.id = ts.section_id
JOIN courses co ON co.id = ts.course_id
LEFT JOIN users u ON u.id = ts.teacher_id
WHERE ts.institution_id = sqlc.arg(institution_id)::INT
  AND ts.academic_term_id = sqlc.arg(academic_term_id)::INT
  AND ts.day_of_week = sqlc.arg(day_of_week)::SMALLINT
  AND p.start_time < sqlc.arg(end_time)::TIME
  AND p.end_time > sqlc.arg(start_time)::TIME
  AND (
      UPPER(BTRIM(ts.room_number)) = ANY (sqlc.arg(room_codes)::TEXT[])
      OR sqlc.arg(all_sections)::BOOLEAN
      OR ts.section_id = ANY (sqlc.arg(section_ids)::BIGINT[])
      OR ts.teacher_id = sqlc.narg(teacher_id)::BIGINT
  )
ORDER BY p.start_time, cl.name, ts.id
LIMIT 50;

-- How many people a booking expects: its active students (the whole school's,
-- or those of its grades, sections, placed or enrolled, and named), and the
-- active accounts it names or whose role it names (or, all_users, every one)
-- name: CountAudienceHeadcount :one
SELECT (
    (SELECT COUNT(*)
     FROM students s
     LEFT JOIN classes c ON c.id = s.section_id
     WHERE s.institution_id = sqlc.arg(institution_id)::INT
       AND s.enrollment_status = 'active'
       AND NOT sqlc.arg(all_users)::BOOLEAN
       AND (
           sqlc.arg(whole_school)::BOOLEAN
           OR s.id = ANY (sqlc.arg(student_ids)::BIGINT[])
           OR s.section_id = ANY (sqlc.arg(section_ids)::BIGINT[])
           OR COALESCE(s.grade_id, c.grade_id)::BIGINT = ANY (sqlc.arg(grade_ids)::BIGINT[])
           OR EXISTS (SELECT 1 FROM class_enrolments ce
                      WHERE ce.student_id = s.user_id AND ce.class_id = ANY (sqlc.arg(section_ids)::BIGINT[]))
       ))
    +
    (SELECT COUNT(*)
     FROM users u
     WHERE u.institution_id = sqlc.arg(institution_id)::INT
       AND u.status = 'active'
       AND (
           sqlc.arg(all_users)::BOOLEAN
           OR u.id = ANY (sqlc.arg(user_ids)::BIGINT[])
           OR u.role_id::BIGINT = ANY (sqlc.arg(role_ids)::BIGINT[])
       ))
)::BIGINT AS headcount;

-- ── Links: courses, assessments, supervisors ───────────────────

-- name: GetSchedulingCourse :one
SELECT id, name, code, status
FROM courses
WHERE id = sqlc.arg(id)::INT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: ListSchedulingCourses :many
SELECT id, name, code
FROM courses
WHERE institution_id = sqlc.arg(institution_id)::INT AND status = 'active'
ORDER BY name, id
LIMIT 500;

-- name: GetLinkableAssessment :one
SELECT a.id, a.title, a.course_id, a.section_id, a.grade_id, a.academic_term_id,
       a.created_by_user_id, a.status, a.assessment_type, a.assessment_date
FROM assessments a
WHERE a.id = sqlc.arg(id)::BIGINT AND a.institution_id = sqlc.arg(institution_id)::INT;

-- The assessments a booking may be linked to, newest first: a course's, or
-- without one those of every active course; of the current, active or
-- upcoming terms; with a teacher, those they set or whose section they teach
-- (as FilterTeacherSectionIDs). Each carries its course, grade and section,
-- so picking one can fill them in.
-- name: ListLinkableAssessments :many
SELECT a.id, a.title, a.assessment_type, a.assessment_date, a.status,
       COALESCE(c.name, g.name)::TEXT AS scope_name,
       a.course_id, co.name::TEXT AS course_name, a.grade_id, a.section_id
FROM assessments a
JOIN academic_terms t ON t.id = a.academic_term_id
JOIN grades g ON g.id = a.grade_id
JOIN courses co ON co.id = a.course_id
LEFT JOIN classes c ON c.id = a.section_id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(course_id)::INT IS NULL OR a.course_id = sqlc.narg(course_id)::INT)
  -- Across courses, only the active ones (those the composer offers)
  AND (sqlc.narg(course_id)::INT IS NOT NULL OR co.status = 'active')
  AND (t.is_current OR t.status IN ('active', 'upcoming'))
  AND (sqlc.narg(teacher_user_id)::BIGINT IS NULL
       OR a.created_by_user_id = sqlc.narg(teacher_user_id)::BIGINT
       OR (a.section_id IS NOT NULL AND (
           c.teacher_id = sqlc.narg(teacher_user_id)::BIGINT
           OR EXISTS (SELECT 1 FROM course_assignments ca
                      WHERE ca.section_id = a.section_id AND ca.teacher_id = sqlc.narg(teacher_user_id)::BIGINT AND ca.status = 'active')
           OR EXISTS (SELECT 1 FROM timetable_slots ts
                      WHERE ts.section_id = a.section_id AND ts.teacher_id = sqlc.narg(teacher_user_id)::BIGINT))))
ORDER BY a.assessment_date DESC, a.id DESC
LIMIT 50;

-- An account that may supervise: whether it is active, and whether it is a
-- learner (who never supervises)
-- name: GetSchedulingUser :one
SELECT u.id, u.full_name, (u.status = 'active')::BOOLEAN AS active,
       EXISTS (SELECT 1 FROM students s WHERE s.user_id = u.id AND s.institution_id = u.institution_id)::BOOLEAN AS is_student
FROM users u
WHERE u.id = sqlc.arg(id)::BIGINT AND u.institution_id = sqlc.arg(institution_id)::INT;

-- Active accounts that are not learners, matching a name or email: who may
-- supervise
-- name: SearchSchedulingSupervisors :many
SELECT u.id, u.full_name, u.email, COALESCE(r.name, '')::TEXT AS role_name
FROM users u
LEFT JOIN roles r ON r.id = u.role_id
WHERE u.institution_id = sqlc.arg(institution_id)::INT
  AND u.status = 'active'
  AND NOT EXISTS (SELECT 1 FROM students s WHERE s.user_id = u.id AND s.institution_id = u.institution_id)
  AND NOT EXISTS (SELECT 1 FROM guardians gd WHERE gd.user_id = u.id AND gd.institution_id = u.institution_id)
  AND (sqlc.arg(search)::TEXT = '' OR u.full_name ILIKE sqlc.arg(search)::TEXT OR u.email ILIKE sqlc.arg(search)::TEXT)
ORDER BY u.full_name, u.id
LIMIT sqlc.arg(page_limit)::INT;

-- ── Bookings ────────────────────────────────────────────────────

-- name: CreateScheduledEvent :one
INSERT INTO scheduled_events (
    institution_id, academic_term_id, event_type, title, description, venue_id,
    starts_at, ends_at, utc_offset_minutes, status, audience_type, recipient_group,
    course_id, assessment_id, supervisor_user_id, created_by_user_id
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.narg(academic_term_id)::INT, sqlc.arg(event_type)::TEXT,
    sqlc.arg(title)::TEXT, sqlc.arg(description)::TEXT, sqlc.arg(venue_id)::BIGINT,
    sqlc.arg(starts_at)::TIMESTAMPTZ, sqlc.arg(ends_at)::TIMESTAMPTZ, sqlc.arg(utc_offset_minutes)::INT,
    sqlc.arg(status)::TEXT, sqlc.arg(audience_type)::TEXT, sqlc.arg(recipient_group)::TEXT,
    sqlc.narg(course_id)::INT, sqlc.narg(assessment_id)::BIGINT, sqlc.narg(supervisor_user_id)::BIGINT,
    sqlc.arg(created_by_user_id)::BIGINT
)
RETURNING id;

-- name: GetScheduledEventByID :one
SELECT
    -- shared:schedule_event_columns:begin
    e.id, e.event_type, e.title, e.description, e.status, e.starts_at, e.ends_at, e.utc_offset_minutes,
    e.audience_type, e.recipient_group, e.academic_term_id,
    e.course_id, COALESCE(co.name, '')::TEXT AS course_name,
    e.assessment_id, COALESCE(asm.title, '')::TEXT AS assessment_title,
    e.supervisor_user_id, COALESCE(su.full_name, '')::TEXT AS supervisor_name,
    e.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name,
    e.cancelled_at, e.cancellation_reason, e.created_at, e.updated_at,
    v.id AS venue_id, v.name AS venue_name, v.code AS venue_code, v.venue_type AS venue_type,
    v.building AS venue_building, v.floor AS venue_floor, v.capacity AS venue_capacity, v.status AS venue_status
    -- shared:schedule_event_columns:end
FROM scheduled_events e
JOIN venues v ON v.id = e.venue_id AND v.institution_id = e.institution_id
LEFT JOIN courses co ON co.id = e.course_id
LEFT JOIN assessments asm ON asm.id = e.assessment_id AND asm.institution_id = e.institution_id
LEFT JOIN users su ON su.id = e.supervisor_user_id
LEFT JOIN users cu ON cu.id = e.created_by_user_id
WHERE e.id = sqlc.arg(id)::BIGINT AND e.institution_id = sqlc.arg(institution_id)::INT;

-- A booking about to be changed, locked until the change commits
-- name: GetScheduledEventForUpdate :one
SELECT *
FROM scheduled_events
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
FOR UPDATE;

-- name: UpdateScheduledEvent :one
UPDATE scheduled_events
SET academic_term_id = sqlc.narg(academic_term_id)::INT,
    event_type = sqlc.arg(event_type)::TEXT,
    title = sqlc.arg(title)::TEXT,
    description = sqlc.arg(description)::TEXT,
    venue_id = sqlc.arg(venue_id)::BIGINT,
    starts_at = sqlc.arg(starts_at)::TIMESTAMPTZ,
    ends_at = sqlc.arg(ends_at)::TIMESTAMPTZ,
    utc_offset_minutes = sqlc.arg(utc_offset_minutes)::INT,
    status = sqlc.arg(status)::TEXT,
    audience_type = sqlc.arg(audience_type)::TEXT,
    recipient_group = sqlc.arg(recipient_group)::TEXT,
    course_id = sqlc.narg(course_id)::INT,
    assessment_id = sqlc.narg(assessment_id)::BIGINT,
    supervisor_user_id = sqlc.narg(supervisor_user_id)::BIGINT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
  AND status IN ('draft', 'scheduled')
RETURNING id;

-- Confirms a draft, or completes a confirmed booking
-- name: SetScheduledEventStatus :one
UPDATE scheduled_events
SET status = sqlc.arg(status)::TEXT, updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
  AND status IN ('draft', 'scheduled')
RETURNING id;

-- name: CancelScheduledEvent :one
UPDATE scheduled_events
SET status = 'cancelled', cancelled_at = NOW(), cancellation_reason = sqlc.arg(reason)::TEXT, updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
  AND status IN ('draft', 'scheduled')
RETURNING id;

-- Removes a booking for good (its selectors cascade)
-- name: DeleteScheduledEvent :execrows
DELETE FROM scheduled_events
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: DeleteScheduledEventTargets :exec
DELETE FROM scheduled_event_targets
WHERE event_id = sqlc.arg(event_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- Selectors of one booking: arrays of equal length, unnested side by side
-- name: InsertScheduledEventTargetsBatch :exec
INSERT INTO scheduled_event_targets (event_id, institution_id, target_type, target_id)
SELECT sqlc.arg(event_id)::BIGINT, sqlc.arg(institution_id)::INT, t.target_type, t.target_id
FROM (
    SELECT
        unnest(sqlc.arg(target_types)::TEXT[]) AS target_type,
        unnest(sqlc.arg(target_ids)::BIGINT[]) AS target_id
) AS t
ON CONFLICT (event_id, target_type, target_id) DO NOTHING;

-- name: ListScheduledEventTargets :many
SELECT target_type, target_id
FROM scheduled_event_targets
WHERE event_id = sqlc.arg(event_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
ORDER BY target_type, target_id;

-- The selectors of a page of bookings with what they name, in one query. A
-- selector whose record is gone reads as an empty label.
-- name: ListScheduleTargetLabels :many
SELECT
    t.event_id, t.target_type, t.target_id,
    COALESCE(CASE t.target_type
        WHEN 'grade' THEN g.name
        WHEN 'section' THEN cl.name
        WHEN 'role' THEN r.name
        WHEN 'student' THEN su.full_name
        WHEN 'user' THEN uu.full_name
    END, '')::TEXT AS label
FROM scheduled_event_targets t
LEFT JOIN grades g ON t.target_type = 'grade' AND g.id = t.target_id AND g.institution_id = t.institution_id
LEFT JOIN classes cl ON t.target_type = 'section' AND cl.id = t.target_id AND cl.institution_id = t.institution_id
LEFT JOIN roles r ON t.target_type = 'role' AND r.id = t.target_id AND r.institution_id = t.institution_id
LEFT JOIN students s ON t.target_type = 'student' AND s.id = t.target_id AND s.institution_id = t.institution_id
LEFT JOIN users su ON su.id = s.user_id
LEFT JOIN users uu ON t.target_type = 'user' AND uu.id = t.target_id AND uu.institution_id = t.institution_id
WHERE t.institution_id = sqlc.arg(institution_id)::INT
  AND t.event_id = ANY (sqlc.arg(event_ids)::BIGINT[])
ORDER BY t.event_id, t.target_type, label, t.target_id;

-- The schedule board: an institution's bookings of some types (a module's:
-- tests and exams, or events) overlapping a window, in time order, cut on
-- (starts_at, id). Drafts are their author's, unless all_drafts (the
-- module's manage permission); created_by holds an account to its own
-- bookings.
-- name: ListScheduledEventsCursor :many
SELECT
    -- shared:schedule_event_columns:begin
    e.id, e.event_type, e.title, e.description, e.status, e.starts_at, e.ends_at, e.utc_offset_minutes,
    e.audience_type, e.recipient_group, e.academic_term_id,
    e.course_id, COALESCE(co.name, '')::TEXT AS course_name,
    e.assessment_id, COALESCE(asm.title, '')::TEXT AS assessment_title,
    e.supervisor_user_id, COALESCE(su.full_name, '')::TEXT AS supervisor_name,
    e.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name,
    e.cancelled_at, e.cancellation_reason, e.created_at, e.updated_at,
    v.id AS venue_id, v.name AS venue_name, v.code AS venue_code, v.venue_type AS venue_type,
    v.building AS venue_building, v.floor AS venue_floor, v.capacity AS venue_capacity, v.status AS venue_status
    -- shared:schedule_event_columns:end
FROM scheduled_events e
JOIN venues v ON v.id = e.venue_id AND v.institution_id = e.institution_id
LEFT JOIN courses co ON co.id = e.course_id
LEFT JOIN assessments asm ON asm.id = e.assessment_id AND asm.institution_id = e.institution_id
LEFT JOIN users su ON su.id = e.supervisor_user_id
LEFT JOIN users cu ON cu.id = e.created_by_user_id
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
  AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
  AND e.ends_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity')
  AND e.event_type = ANY (sqlc.arg(event_types)::TEXT[])
  AND (sqlc.arg(event_type)::TEXT = '' OR e.event_type = sqlc.arg(event_type)::TEXT)
  AND (sqlc.arg(status)::TEXT = '' OR e.status = sqlc.arg(status)::TEXT)
  AND (sqlc.narg(venue_id)::BIGINT IS NULL OR e.venue_id = sqlc.narg(venue_id)::BIGINT)
  AND (sqlc.narg(course_id)::INT IS NULL OR e.course_id = sqlc.narg(course_id)::INT)
  AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR e.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
  AND (e.status <> 'draft' OR sqlc.arg(all_drafts)::BOOLEAN OR e.created_by_user_id = sqlc.arg(actor_user_id)::BIGINT)
  AND (sqlc.arg(search)::TEXT = ''
       OR e.title ILIKE sqlc.arg(search)::TEXT
       OR v.name ILIKE sqlc.arg(search)::TEXT)
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (e.starts_at, e.id) > (sqlc.arg(after_starts_at)::TIMESTAMPTZ, sqlc.arg(after_id)::BIGINT))
ORDER BY e.starts_at, e.id
LIMIT sqlc.arg(page_limit)::INT;

-- An account's own schedule of some types (a module's), what concerns it
-- (see the blocks above), in time order, cut on (starts_at, id), within a
-- window. Never a draft; cancelled and completed bookings stay, marked as
-- such.
-- name: ListMyScheduledEventsCursor :many
WITH
-- shared:schedule_actor_scope:begin
actor_scope AS MATERIALIZED (
    SELECT
        u.id AS user_id,
        COALESCE(u.role_id, 0)::BIGINT AS role_id,
        st.id AS student_id,
        (st.id IS NOT NULL) AS is_active_student,
        -- Its own grades and sections: where it is placed, and every active
        -- class it is enrolled in
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.grade_ids, st.grade_id), NULL) END)::BIGINT[] AS student_grade_ids,
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.section_ids, st.section_id), NULL) END)::BIGINT[] AS student_section_ids,
        w.ward_ids,
        w.ward_grade_ids,
        w.ward_section_ids
    FROM users u
    LEFT JOIN LATERAL (
        SELECT s.id, COALESCE(s.grade_id, c.grade_id)::BIGINT AS grade_id, s.section_id
        FROM students s
        LEFT JOIN classes c ON c.id = s.section_id
        WHERE s.user_id = u.id AND s.institution_id = u.institution_id AND s.enrollment_status = 'active'
        LIMIT 1
    ) st ON TRUE
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE ce.student_id = u.id
    ) se
    -- Its active wards (or the one ward asked for), and theirs the same way
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(DISTINCT ws.id), '{}')::BIGINT[] AS ward_ids,
            COALESCE(
                array_agg(DISTINCT COALESCE(ws.grade_id, wc.grade_id)::BIGINT)
                    FILTER (WHERE COALESCE(ws.grade_id, wc.grade_id) IS NOT NULL)
                || array_agg(DISTINCT ec.grade_id::BIGINT) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_grade_ids,
            COALESCE(
                array_agg(DISTINCT ws.section_id) FILTER (WHERE ws.section_id IS NOT NULL)
                || array_agg(DISTINCT ec.id) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_section_ids
        FROM guardians g
        JOIN student_guardians sg ON sg.guardian_id = g.id
        JOIN students ws ON ws.id = sg.student_id AND ws.institution_id = u.institution_id AND ws.enrollment_status = 'active'
        LEFT JOIN classes wc ON wc.id = ws.section_id
        LEFT JOIN class_enrolments ce ON ce.student_id = ws.user_id
        LEFT JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE g.user_id = u.id AND g.institution_id = u.institution_id
          AND (sqlc.narg(ward_id)::BIGINT IS NULL OR ws.id = sqlc.narg(ward_id)::BIGINT)
    ) w
    WHERE u.id = sqlc.arg(user_id)::BIGINT
      AND u.institution_id = sqlc.arg(institution_id)::INT
      AND u.status = 'active'
)
-- shared:schedule_actor_scope:end
,
-- shared:schedule_candidates:begin
candidates AS (
    -- School-wide bookings in the window: a range of idx_scheduled_events_inst_school
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.audience_type = 'school' AND e.status <> 'draft'
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
      AND EXISTS (SELECT 1 FROM actor_scope)
    UNION
    -- Its duties (idx_scheduled_events_inst_supervisor)
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.supervisor_user_id = (SELECT sc.user_id FROM actor_scope sc)
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
    UNION
    -- What it booked itself (idx_scheduled_events_inst_creator)
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.created_by_user_id = (SELECT sc.user_id FROM actor_scope sc)
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
    UNION
    -- One arm per selector type, each an index range of
    -- idx_scheduled_event_targets_lookup: the actor's ids are scalar
    -- subqueries (evaluated once, before the scan), never join columns. No
    -- array holds a NULL.
    SELECT sel.event_id
    FROM (
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'role'
          AND t.target_id = (SELECT sc.role_id FROM actor_scope sc)
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'user'
          AND t.target_id = (SELECT sc.user_id FROM actor_scope sc)
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
          AND t.target_id = ANY ((SELECT sc.student_grade_ids || sc.ward_grade_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
          AND t.target_id = ANY ((SELECT sc.student_section_ids || sc.ward_section_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
          AND t.target_id = ANY ((SELECT array_remove(array_append(sc.ward_ids, sc.student_id), NULL) FROM actor_scope sc)::BIGINT[])
    ) sel
)
-- shared:schedule_candidates:end
SELECT
    -- shared:schedule_event_columns:begin
    e.id, e.event_type, e.title, e.description, e.status, e.starts_at, e.ends_at, e.utc_offset_minutes,
    e.audience_type, e.recipient_group, e.academic_term_id,
    e.course_id, COALESCE(co.name, '')::TEXT AS course_name,
    e.assessment_id, COALESCE(asm.title, '')::TEXT AS assessment_title,
    e.supervisor_user_id, COALESCE(su.full_name, '')::TEXT AS supervisor_name,
    e.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name,
    e.cancelled_at, e.cancellation_reason, e.created_at, e.updated_at,
    v.id AS venue_id, v.name AS venue_name, v.code AS venue_code, v.venue_type AS venue_type,
    v.building AS venue_building, v.floor AS venue_floor, v.capacity AS venue_capacity, v.status AS venue_status
    -- shared:schedule_event_columns:end
FROM candidates cand
JOIN scheduled_events e ON e.id = cand.id
JOIN venues v ON v.id = e.venue_id AND v.institution_id = e.institution_id
CROSS JOIN actor_scope sc
LEFT JOIN courses co ON co.id = e.course_id
LEFT JOIN assessments asm ON asm.id = e.assessment_id AND asm.institution_id = e.institution_id
LEFT JOIN users su ON su.id = e.supervisor_user_id
LEFT JOIN users cu ON cu.id = e.created_by_user_id
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.ends_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity')
  AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
  AND e.event_type = ANY (sqlc.arg(event_types)::TEXT[])
  AND (sqlc.arg(event_type)::TEXT = '' OR e.event_type = sqlc.arg(event_type)::TEXT)
  AND (sqlc.arg(status)::TEXT = '' OR e.status = sqlc.arg(status)::TEXT)
  -- shared:schedule_eligibility:begin
  AND e.status <> 'draft'
  AND (
      e.supervisor_user_id = sc.user_id
      OR e.created_by_user_id = sc.user_id
      OR (e.audience_type = 'school' AND (
          e.recipient_group = 'all'
          OR (e.recipient_group IN ('students_and_parents', 'students') AND sc.is_active_student)
          OR (e.recipient_group IN ('students_and_parents', 'parents') AND cardinality(sc.ward_ids) > 0)
      ))
      OR (e.audience_type = 'roles' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'role'
            AND t.target_id = sc.role_id AND t.event_id = e.id
      ))
      OR (e.audience_type = 'grades' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'grade' AND t.event_id = e.id
            AND ((e.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_grade_ids))
                 OR (e.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_grade_ids)))
      ))
      OR (e.audience_type = 'sections' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'section' AND t.event_id = e.id
            AND ((e.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_section_ids))
                 OR (e.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_section_ids)))
      ))
      OR (e.audience_type = 'individuals' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.event_id = e.id
            AND ((t.target_type = 'user' AND t.target_id = sc.user_id)
                 OR (t.target_type = 'student'
                     AND ((e.recipient_group IN ('all', 'students_and_parents', 'students') AND t.target_id = sc.student_id)
                          OR (e.recipient_group IN ('all', 'students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_ids)))))
      ))
  )
  -- shared:schedule_eligibility:end
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (e.starts_at, e.id) > (sqlc.arg(after_starts_at)::TIMESTAMPTZ, sqlc.arg(after_id)::BIGINT))
ORDER BY e.starts_at, e.id
LIMIT sqlc.arg(page_limit)::INT;

-- Whether one booking is on an account's own schedule (as
-- ListMyScheduledEventsCursor, any time)
-- name: CheckScheduledEventVisible :one
WITH
-- shared:schedule_actor_scope:begin
actor_scope AS MATERIALIZED (
    SELECT
        u.id AS user_id,
        COALESCE(u.role_id, 0)::BIGINT AS role_id,
        st.id AS student_id,
        (st.id IS NOT NULL) AS is_active_student,
        -- Its own grades and sections: where it is placed, and every active
        -- class it is enrolled in
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.grade_ids, st.grade_id), NULL) END)::BIGINT[] AS student_grade_ids,
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.section_ids, st.section_id), NULL) END)::BIGINT[] AS student_section_ids,
        w.ward_ids,
        w.ward_grade_ids,
        w.ward_section_ids
    FROM users u
    LEFT JOIN LATERAL (
        SELECT s.id, COALESCE(s.grade_id, c.grade_id)::BIGINT AS grade_id, s.section_id
        FROM students s
        LEFT JOIN classes c ON c.id = s.section_id
        WHERE s.user_id = u.id AND s.institution_id = u.institution_id AND s.enrollment_status = 'active'
        LIMIT 1
    ) st ON TRUE
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE ce.student_id = u.id
    ) se
    -- Its active wards (or the one ward asked for), and theirs the same way
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(DISTINCT ws.id), '{}')::BIGINT[] AS ward_ids,
            COALESCE(
                array_agg(DISTINCT COALESCE(ws.grade_id, wc.grade_id)::BIGINT)
                    FILTER (WHERE COALESCE(ws.grade_id, wc.grade_id) IS NOT NULL)
                || array_agg(DISTINCT ec.grade_id::BIGINT) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_grade_ids,
            COALESCE(
                array_agg(DISTINCT ws.section_id) FILTER (WHERE ws.section_id IS NOT NULL)
                || array_agg(DISTINCT ec.id) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_section_ids
        FROM guardians g
        JOIN student_guardians sg ON sg.guardian_id = g.id
        JOIN students ws ON ws.id = sg.student_id AND ws.institution_id = u.institution_id AND ws.enrollment_status = 'active'
        LEFT JOIN classes wc ON wc.id = ws.section_id
        LEFT JOIN class_enrolments ce ON ce.student_id = ws.user_id
        LEFT JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE g.user_id = u.id AND g.institution_id = u.institution_id
          AND (sqlc.narg(ward_id)::BIGINT IS NULL OR ws.id = sqlc.narg(ward_id)::BIGINT)
    ) w
    WHERE u.id = sqlc.arg(user_id)::BIGINT
      AND u.institution_id = sqlc.arg(institution_id)::INT
      AND u.status = 'active'
)
-- shared:schedule_actor_scope:end
,
-- shared:schedule_candidates:begin
candidates AS (
    -- School-wide bookings in the window: a range of idx_scheduled_events_inst_school
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.audience_type = 'school' AND e.status <> 'draft'
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
      AND EXISTS (SELECT 1 FROM actor_scope)
    UNION
    -- Its duties (idx_scheduled_events_inst_supervisor)
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.supervisor_user_id = (SELECT sc.user_id FROM actor_scope sc)
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
    UNION
    -- What it booked itself (idx_scheduled_events_inst_creator)
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.created_by_user_id = (SELECT sc.user_id FROM actor_scope sc)
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
    UNION
    -- One arm per selector type, each an index range of
    -- idx_scheduled_event_targets_lookup: the actor's ids are scalar
    -- subqueries (evaluated once, before the scan), never join columns. No
    -- array holds a NULL.
    SELECT sel.event_id
    FROM (
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'role'
          AND t.target_id = (SELECT sc.role_id FROM actor_scope sc)
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'user'
          AND t.target_id = (SELECT sc.user_id FROM actor_scope sc)
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
          AND t.target_id = ANY ((SELECT sc.student_grade_ids || sc.ward_grade_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
          AND t.target_id = ANY ((SELECT sc.student_section_ids || sc.ward_section_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
          AND t.target_id = ANY ((SELECT array_remove(array_append(sc.ward_ids, sc.student_id), NULL) FROM actor_scope sc)::BIGINT[])
    ) sel
)
-- shared:schedule_candidates:end
SELECT e.id
FROM candidates cand
JOIN scheduled_events e ON e.id = cand.id
CROSS JOIN actor_scope sc
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.id = sqlc.arg(event_id)::BIGINT
  -- shared:schedule_eligibility:begin
  AND e.status <> 'draft'
  AND (
      e.supervisor_user_id = sc.user_id
      OR e.created_by_user_id = sc.user_id
      OR (e.audience_type = 'school' AND (
          e.recipient_group = 'all'
          OR (e.recipient_group IN ('students_and_parents', 'students') AND sc.is_active_student)
          OR (e.recipient_group IN ('students_and_parents', 'parents') AND cardinality(sc.ward_ids) > 0)
      ))
      OR (e.audience_type = 'roles' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'role'
            AND t.target_id = sc.role_id AND t.event_id = e.id
      ))
      OR (e.audience_type = 'grades' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'grade' AND t.event_id = e.id
            AND ((e.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_grade_ids))
                 OR (e.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_grade_ids)))
      ))
      OR (e.audience_type = 'sections' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'section' AND t.event_id = e.id
            AND ((e.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_section_ids))
                 OR (e.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_section_ids)))
      ))
      OR (e.audience_type = 'individuals' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.event_id = e.id
            AND ((t.target_type = 'user' AND t.target_id = sc.user_id)
                 OR (t.target_type = 'student'
                     AND ((e.recipient_group IN ('all', 'students_and_parents', 'students') AND t.target_id = sc.student_id)
                          OR (e.recipient_group IN ('all', 'students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_ids)))))
      ))
  )
  -- shared:schedule_eligibility:end
;

-- ── Exam summaries ──────────────────────────────────────────────

-- The examination board's figures, in one round trip, each read from a
-- bounded range of idx_scheduled_events_inst_type_status_start (index only,
-- its other columns included), however long the history:
--   - live: confirmed and held bookings starting after day_start - 14 days
--     (a booking lasts at most 14 days), which is every one still to end,
--     those overlapping the viewer's day [day_start, day_end) and the venues
--     they hold, and those in the coming week (to week_end);
--   - drafts (the actor's own unless all_drafts) and completed ones, counted
--     over the status's range.
-- created_by holds an account to its own bookings.
-- name: GetExamBoardSummary :one
WITH live AS MATERIALIZED (
    SELECT e.status, e.starts_at, e.ends_at, e.venue_id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.event_type = ANY (sqlc.arg(event_types)::TEXT[])
      AND e.status IN ('scheduled', 'completed')
      AND e.starts_at > sqlc.arg(day_start)::TIMESTAMPTZ - INTERVAL '14 days'
      AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR e.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
)
SELECT
    (SELECT COUNT(*) FROM live l
     WHERE l.status = 'scheduled' AND l.ends_at > sqlc.arg(now_at)::TIMESTAMPTZ)::BIGINT AS upcoming_count,
    (SELECT COUNT(*) FROM live l
     WHERE l.starts_at < sqlc.arg(day_end)::TIMESTAMPTZ AND l.ends_at > sqlc.arg(day_start)::TIMESTAMPTZ)::BIGINT AS today_count,
    (SELECT COUNT(*) FROM live l
     WHERE l.status = 'scheduled' AND l.ends_at > sqlc.arg(now_at)::TIMESTAMPTZ
       AND l.starts_at < sqlc.arg(week_end)::TIMESTAMPTZ)::BIGINT AS this_week_count,
    (SELECT COUNT(*) FROM scheduled_events e
     WHERE e.institution_id = sqlc.arg(institution_id)::INT
       AND e.event_type = ANY (sqlc.arg(event_types)::TEXT[])
       AND e.status = 'draft'
       AND (sqlc.arg(all_drafts)::BOOLEAN OR e.created_by_user_id = sqlc.arg(actor_user_id)::BIGINT)
       AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR e.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT))::BIGINT AS draft_count,
    (SELECT COUNT(*) FROM scheduled_events e
     WHERE e.institution_id = sqlc.arg(institution_id)::INT
       AND e.event_type = ANY (sqlc.arg(event_types)::TEXT[])
       AND e.status = 'completed'
       AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR e.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT))::BIGINT AS completed_count,
    (SELECT COUNT(DISTINCT l.venue_id) FROM live l
     WHERE l.starts_at < sqlc.arg(day_end)::TIMESTAMPTZ AND l.ends_at > sqlc.arg(day_start)::TIMESTAMPTZ)::BIGINT AS halls_booked_today;

-- An account's own exam figures (what ListMyScheduledEventsCursor lists, at
-- any time, of some types): confirmed ones still to end, those overlapping
-- its day [day_start, day_end), those in the coming week (to week_end), and
-- completed ones.
-- name: GetMyExamSummary :one
WITH
-- shared:schedule_actor_scope:begin
actor_scope AS MATERIALIZED (
    SELECT
        u.id AS user_id,
        COALESCE(u.role_id, 0)::BIGINT AS role_id,
        st.id AS student_id,
        (st.id IS NOT NULL) AS is_active_student,
        -- Its own grades and sections: where it is placed, and every active
        -- class it is enrolled in
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.grade_ids, st.grade_id), NULL) END)::BIGINT[] AS student_grade_ids,
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.section_ids, st.section_id), NULL) END)::BIGINT[] AS student_section_ids,
        w.ward_ids,
        w.ward_grade_ids,
        w.ward_section_ids
    FROM users u
    LEFT JOIN LATERAL (
        SELECT s.id, COALESCE(s.grade_id, c.grade_id)::BIGINT AS grade_id, s.section_id
        FROM students s
        LEFT JOIN classes c ON c.id = s.section_id
        WHERE s.user_id = u.id AND s.institution_id = u.institution_id AND s.enrollment_status = 'active'
        LIMIT 1
    ) st ON TRUE
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE ce.student_id = u.id
    ) se
    -- Its active wards (or the one ward asked for), and theirs the same way
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(DISTINCT ws.id), '{}')::BIGINT[] AS ward_ids,
            COALESCE(
                array_agg(DISTINCT COALESCE(ws.grade_id, wc.grade_id)::BIGINT)
                    FILTER (WHERE COALESCE(ws.grade_id, wc.grade_id) IS NOT NULL)
                || array_agg(DISTINCT ec.grade_id::BIGINT) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_grade_ids,
            COALESCE(
                array_agg(DISTINCT ws.section_id) FILTER (WHERE ws.section_id IS NOT NULL)
                || array_agg(DISTINCT ec.id) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_section_ids
        FROM guardians g
        JOIN student_guardians sg ON sg.guardian_id = g.id
        JOIN students ws ON ws.id = sg.student_id AND ws.institution_id = u.institution_id AND ws.enrollment_status = 'active'
        LEFT JOIN classes wc ON wc.id = ws.section_id
        LEFT JOIN class_enrolments ce ON ce.student_id = ws.user_id
        LEFT JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE g.user_id = u.id AND g.institution_id = u.institution_id
          AND (sqlc.narg(ward_id)::BIGINT IS NULL OR ws.id = sqlc.narg(ward_id)::BIGINT)
    ) w
    WHERE u.id = sqlc.arg(user_id)::BIGINT
      AND u.institution_id = sqlc.arg(institution_id)::INT
      AND u.status = 'active'
)
-- shared:schedule_actor_scope:end
,
-- shared:schedule_candidates:begin
candidates AS (
    -- School-wide bookings in the window: a range of idx_scheduled_events_inst_school
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.audience_type = 'school' AND e.status <> 'draft'
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
      AND EXISTS (SELECT 1 FROM actor_scope)
    UNION
    -- Its duties (idx_scheduled_events_inst_supervisor)
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.supervisor_user_id = (SELECT sc.user_id FROM actor_scope sc)
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
    UNION
    -- What it booked itself (idx_scheduled_events_inst_creator)
    SELECT e.id
    FROM scheduled_events e
    WHERE e.institution_id = sqlc.arg(institution_id)::INT
      AND e.created_by_user_id = (SELECT sc.user_id FROM actor_scope sc)
      AND e.starts_at > COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity') - INTERVAL '14 days'
      AND e.starts_at < COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
    UNION
    -- One arm per selector type, each an index range of
    -- idx_scheduled_event_targets_lookup: the actor's ids are scalar
    -- subqueries (evaluated once, before the scan), never join columns. No
    -- array holds a NULL.
    SELECT sel.event_id
    FROM (
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'role'
          AND t.target_id = (SELECT sc.role_id FROM actor_scope sc)
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'user'
          AND t.target_id = (SELECT sc.user_id FROM actor_scope sc)
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
          AND t.target_id = ANY ((SELECT sc.student_grade_ids || sc.ward_grade_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
          AND t.target_id = ANY ((SELECT sc.student_section_ids || sc.ward_section_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.event_id FROM scheduled_event_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
          AND t.target_id = ANY ((SELECT array_remove(array_append(sc.ward_ids, sc.student_id), NULL) FROM actor_scope sc)::BIGINT[])
    ) sel
)
-- shared:schedule_candidates:end
SELECT
    COUNT(*) FILTER (WHERE e.status = 'scheduled' AND e.ends_at > sqlc.arg(now_at)::TIMESTAMPTZ)::BIGINT AS upcoming_count,
    COUNT(*) FILTER (WHERE e.status IN ('scheduled', 'completed')
                       AND e.starts_at < sqlc.arg(day_end)::TIMESTAMPTZ
                       AND e.ends_at > sqlc.arg(day_start)::TIMESTAMPTZ)::BIGINT AS today_count,
    COUNT(*) FILTER (WHERE e.status = 'scheduled' AND e.ends_at > sqlc.arg(now_at)::TIMESTAMPTZ
                       AND e.starts_at < sqlc.arg(week_end)::TIMESTAMPTZ)::BIGINT AS this_week_count,
    COUNT(*) FILTER (WHERE e.status = 'completed')::BIGINT AS completed_count
FROM candidates cand
JOIN scheduled_events e ON e.id = cand.id
CROSS JOIN actor_scope sc
WHERE e.institution_id = sqlc.arg(institution_id)::INT
  AND e.event_type = ANY (sqlc.arg(event_types)::TEXT[])
  -- shared:schedule_eligibility:begin
  AND e.status <> 'draft'
  AND (
      e.supervisor_user_id = sc.user_id
      OR e.created_by_user_id = sc.user_id
      OR (e.audience_type = 'school' AND (
          e.recipient_group = 'all'
          OR (e.recipient_group IN ('students_and_parents', 'students') AND sc.is_active_student)
          OR (e.recipient_group IN ('students_and_parents', 'parents') AND cardinality(sc.ward_ids) > 0)
      ))
      OR (e.audience_type = 'roles' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'role'
            AND t.target_id = sc.role_id AND t.event_id = e.id
      ))
      OR (e.audience_type = 'grades' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'grade' AND t.event_id = e.id
            AND ((e.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_grade_ids))
                 OR (e.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_grade_ids)))
      ))
      OR (e.audience_type = 'sections' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.target_type = 'section' AND t.event_id = e.id
            AND ((e.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_section_ids))
                 OR (e.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_section_ids)))
      ))
      OR (e.audience_type = 'individuals' AND EXISTS (
          SELECT 1 FROM scheduled_event_targets t
          WHERE t.institution_id = e.institution_id AND t.event_id = e.id
            AND ((t.target_type = 'user' AND t.target_id = sc.user_id)
                 OR (t.target_type = 'student'
                     AND ((e.recipient_group IN ('all', 'students_and_parents', 'students') AND t.target_id = sc.student_id)
                          OR (e.recipient_group IN ('all', 'students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_ids)))))
      ))
  )
  -- shared:schedule_eligibility:end
;

-- ── Demo data ───────────────────────────────────────────────────

-- Demo institutions with no booking yet, with their current term, an
-- administrator and the lowest grade with an active section this term
-- name: ListDemoSchedulingTargets :many
SELECT i.id AS institution_id, t.id AS academic_term_id,
       COALESCE(adm.id, 0)::BIGINT AS admin_id, COALESCE(gr.id, 0)::BIGINT AS grade_id
FROM institutions i
JOIN academic_terms t ON t.institution_id = i.id AND t.is_current = TRUE
LEFT JOIN LATERAL (
    SELECT a.id FROM users a WHERE a.institution_id = i.id AND a.role = 'admin' ORDER BY a.id LIMIT 1
) adm ON TRUE
LEFT JOIN LATERAL (
    SELECT g.id FROM grades g
    WHERE g.institution_id = i.id
      AND EXISTS (SELECT 1 FROM classes c
                  WHERE c.institution_id = i.id AND c.academic_term_id = t.id AND c.grade_id = g.id AND c.status = 'active')
    ORDER BY g.level_order LIMIT 1
) gr ON TRUE
WHERE i.domain = ANY (sqlc.arg(domains)::TEXT[])
  AND NOT EXISTS (SELECT 1 FROM scheduled_events e WHERE e.institution_id = i.id)
ORDER BY i.id;

-- name: UpsertDemoVenue :one
INSERT INTO venues (institution_id, name, code, venue_type, building, floor, capacity)
VALUES (sqlc.arg(institution_id)::INT, sqlc.arg(name)::TEXT, sqlc.arg(code)::TEXT, sqlc.arg(venue_type)::TEXT,
        sqlc.arg(building)::TEXT, sqlc.arg(floor)::TEXT, sqlc.arg(capacity)::INT)
ON CONFLICT (institution_id, code) DO UPDATE SET updated_at = venues.updated_at
RETURNING id;
