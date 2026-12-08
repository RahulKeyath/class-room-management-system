-- +goose Up

-- Authorization moves from the five role slugs to the permissions roles grant
-- (package rbac). Until now the grants were descriptive only; from here on they
-- decide what every account may do. This migration brings every institution's
-- existing roles to the grants that keep each standard role able to do what it
-- did before, and no more.
--
-- It runs once. Grants are never re-applied at startup, so whatever an
-- institution changes on its roles afterwards stays changed.

-- 1. The permission catalog (rbac.Catalog). Startup seeding upserts the same
-- rows; they are written here too so the grants below can reference them.
INSERT INTO permissions (id, name, description, category) VALUES
    ('attendance.self', 'My Attendance History', 'See your own attendance record, or your linked ward''s.', 'Attendance'),
    ('attendance.view', 'View Attendance Records', 'Inspect class attendance rolls, statistics and trends for the sections you are assigned.', 'Attendance'),
    ('attendance.mark', 'Mark & Submit Attendance', 'Take daily or period attendance for the sections you are assigned.', 'Attendance'),
    ('attendance.edit', 'Attendance Oversight', 'Mark or override attendance in any section, and see school-wide at-risk analytics.', 'Attendance'),
    ('attendance.export', 'Export Attendance Reports', 'Download CSV, Excel and PDF attendance summaries.', 'Attendance'),
    ('academics.view', 'View Academic Structure', 'See academic terms, grades, sections and teachers.', 'Academics'),
    ('academics.manage', 'Manage Academic Structure', 'Create, update and delete terms, grades and sections, and set the current term.', 'Academics'),
    ('academics.courses', 'Course & Assignment Management', 'Manage the course catalog and assign faculty to courses.', 'Academics'),
    ('academics.grades', 'Grading & Marks Entry', 'Set assessments and enter marks for the courses you teach.', 'Academics'),
    ('gradebook.oversight', 'Gradebook Oversight', 'School-wide results and analytics, and managing and publishing any assessment.', 'Academics'),
    ('gradebook.self', 'My Results', 'See your own released results and report card, or your linked ward''s.', 'Academics'),
    ('academics.timetable_self', 'My Timetable', 'See your own teaching or class timetable, or your linked ward''s.', 'Academics'),
    ('academics.timetable', 'View Timetables', 'See any section''s, teacher''s or day''s timetable and the bell schedule.', 'Academics'),
    ('academics.timetable_manage', 'Timetable & Room Scheduling', 'Create, change and delete periods and timetable slots, and check clashes.', 'Academics'),
    ('syllabus.self', 'My Syllabus Progress', 'Follow your own syllabus progress, or your linked ward''s.', 'Syllabus'),
    ('syllabus.view', 'Syllabus Oversight', 'See curriculum blueprints and every section''s progress through them.', 'Syllabus'),
    ('syllabus.deliver', 'Record Syllabus Progress', 'Mark topics and chapters covered in the sections you teach.', 'Syllabus'),
    ('syllabus.manage', 'Curriculum Authoring', 'Author, reorder, copy and delete curriculum blueprints, and record progress in any section.', 'Syllabus'),
    ('students.view', 'View Student Roster', 'Access student records, enrollments and guardians.', 'Students'),
    ('students.edit', 'Manage Student Profiles', 'Enroll new students, update their details and move them between sections.', 'Students'),
    ('students.guardians', 'Guardian Management', 'Link guardians to students and manage their contacts.', 'Students'),
    ('staff.view', 'View Staff Directory', 'See staff profiles, workload and teaching assignments.', 'Staff'),
    ('staff.edit', 'Manage Staff', 'Onboard and update staff, and give them roles without system privileges.', 'Staff'),
    ('system.roles', 'Roles & Access Control', 'Create and edit institutional roles, their permissions and departments.', 'System'),
    ('system.users', 'User Account Provisioning', 'Create user logins, change user roles and revoke sessions.', 'System'),
    ('system.audit', 'Security Audit Logs', 'Inspect detailed logs of user actions and sensitive overrides.', 'System')
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category;

-- 2. Grants that carry what each standard role could already do. Only roles
-- with the standard slugs are touched; custom roles keep their grants as set.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, g.permission_id
FROM roles r
JOIN (VALUES
    ('admin', 'academics.view'),
    ('admin', 'academics.manage'),
    ('admin', 'academics.timetable_manage'),
    ('admin', 'academics.timetable_self'),
    ('admin', 'gradebook.oversight'),
    ('admin', 'syllabus.view'),
    ('admin', 'syllabus.deliver'),
    ('admin', 'syllabus.manage'),
    ('admin', 'staff.view'),
    ('admin', 'staff.edit'),
    -- Staff saw and took attendance in every section, and the at-risk list
    ('staff', 'attendance.edit'),
    ('staff', 'academics.view'),
    ('staff', 'academics.courses'),
    ('staff', 'academics.timetable'),
    ('staff', 'academics.timetable_manage'),
    ('staff', 'gradebook.oversight'),
    ('staff', 'syllabus.view'),
    ('staff', 'staff.view'),
    ('staff', 'staff.edit'),
    ('teacher', 'academics.view'),
    ('teacher', 'academics.timetable_self'),
    ('teacher', 'syllabus.deliver'),
    ('student', 'attendance.self'),
    ('student', 'academics.timetable_self'),
    ('student', 'gradebook.self'),
    ('student', 'syllabus.self'),
    ('parent', 'attendance.self'),
    ('parent', 'academics.timetable_self'),
    ('parent', 'gradebook.self'),
    ('parent', 'syllabus.self'),
    ('exam_coordinator', 'academics.view'),
    ('exam_coordinator', 'gradebook.oversight'),
    ('exam_coordinator', 'academics.timetable_self')
) AS g(slug, permission_id) ON g.slug = r.slug
ON CONFLICT DO NOTHING;

-- 3. Grants the standard system roles carried for show that would now hand out
-- more than those roles ever had: students and parents reading class rosters,
-- school-wide attendance figures and any section's timetable, and teachers
-- managing the course catalog and faculty assignments. Their self-service
-- replacements were granted above.
DELETE FROM role_permissions rp
USING roles r
WHERE rp.role_id = r.id
  AND r.is_system
  AND (
      (r.slug = 'student' AND rp.permission_id IN ('attendance.view', 'academics.timetable'))
      OR (r.slug = 'parent' AND rp.permission_id = 'attendance.view')
      OR (r.slug = 'teacher' AND rp.permission_id = 'academics.courses')
  );

-- 4. Every authenticated request resolves the account's role, and every role
-- change looks up the accounts holding it
CREATE INDEX IF NOT EXISTS idx_roles_institution_status_id ON roles (institution_id, id) INCLUDE (slug, status);
CREATE INDEX IF NOT EXISTS idx_users_institution_role ON users (institution_id, role_id);

-- +goose Down

DROP INDEX IF EXISTS idx_users_institution_role;
DROP INDEX IF EXISTS idx_roles_institution_status_id;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, g.permission_id
FROM roles r
JOIN (VALUES
    ('student', 'attendance.view'),
    ('student', 'academics.timetable'),
    ('parent', 'attendance.view'),
    ('teacher', 'academics.courses')
) AS g(slug, permission_id) ON g.slug = r.slug AND r.is_system
ON CONFLICT DO NOTHING;

-- The permissions this migration introduced, and every grant of them, go
-- (role_permissions cascades)
DELETE FROM permissions WHERE id IN (
    'attendance.self', 'academics.view', 'academics.manage', 'gradebook.oversight', 'gradebook.self',
    'academics.timetable_self', 'academics.timetable_manage', 'syllabus.self', 'syllabus.view',
    'syllabus.deliver', 'syllabus.manage', 'staff.view', 'staff.edit'
);

-- So do the grants of older permissions this migration gave the staff role.
-- (A staff role that held one of them before 00021 loses it too: the two
-- cannot be told apart.)
DELETE FROM role_permissions rp
USING roles r
WHERE rp.role_id = r.id AND r.slug = 'staff'
  AND rp.permission_id IN ('attendance.edit', 'academics.courses', 'academics.timetable');
