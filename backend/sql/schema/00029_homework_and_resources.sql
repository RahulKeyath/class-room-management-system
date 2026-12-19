-- +goose Up

-- Homework, assignments and their submissions, and the shared library of
-- learning resources (package homework, page /homework).
--
-- Publishing is O(targets): an assignment or resource is one row with the
-- few selectors it is addressed by (grades, sections or students, as
-- announcements and bookings are). Who it is for is worked out when a
-- learner reads; a learner's submission row is only written when that
-- learner first saves or submits, never at publish time.
--
-- Uploaded files are never kept in the database: file_objects holds each
-- blob's metadata and its storage key (package storage keeps the bytes). A
-- file starts pending, owned by its uploader alone, and is attached to the
-- one assignment, submission or resource that first references it.
--
-- Every child row carries its parent's institution, and the composite keys
-- (id, institution_id) refuse a row hung off another institution's parent
-- even where row-level security is bypassed.

-- Uploaded files
CREATE TABLE IF NOT EXISTS file_objects (
    id                  BIGSERIAL PRIMARY KEY,
    institution_id      INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    uploaded_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- <institution>/<2-char shard>/<random hex>: never a client's file name
    storage_key         VARCHAR(255) NOT NULL,
    original_name       VARCHAR(255) NOT NULL,
    mime_type           VARCHAR(127) NOT NULL,
    byte_size           BIGINT NOT NULL CHECK (byte_size > 0 AND byte_size <= 20971520),
    sha256_hex          CHAR(64) NOT NULL CHECK (sha256_hex ~ '^[0-9a-f]{64}$'),
    status              VARCHAR(16) NOT NULL DEFAULT 'pending'
                            CHECK (status IN ('pending', 'attached', 'deleted')),
    owner_kind          VARCHAR(32) NOT NULL DEFAULT ''
                            CHECK (owner_kind IN ('', 'assignment', 'submission', 'resource')),
    owner_id            BIGINT,
    -- A pending upload nothing references by then is purged
    expires_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_file_objects_id_institution UNIQUE (id, institution_id),
    CONSTRAINT uq_file_objects_storage_key UNIQUE (storage_key),
    -- An attached file names what it is attached to; a pending one nothing
    CONSTRAINT chk_file_objects_owner CHECK (
        (status = 'attached' AND owner_kind <> '' AND owner_id IS NOT NULL)
        OR (status = 'pending' AND owner_kind = '' AND owner_id IS NULL)
        OR status = 'deleted'
    )
);
-- Expired pending uploads, to purge
CREATE INDEX IF NOT EXISTS idx_file_objects_inst_pending
    ON file_objects (institution_id, expires_at) WHERE status = 'pending';
-- What an assignment, submission or resource holds
CREATE INDEX IF NOT EXISTS idx_file_objects_inst_owner
    ON file_objects (institution_id, owner_kind, owner_id) WHERE status = 'attached';
-- The institution's storage in use, read from the index alone (the quota)
CREATE INDEX IF NOT EXISTS idx_file_objects_inst_live_bytes
    ON file_objects (institution_id) INCLUDE (byte_size) WHERE status IN ('pending', 'attached');

-- Homework, assignments, projects and worksheets
CREATE TABLE IF NOT EXISTS homework_assignments (
    id                     BIGSERIAL PRIMARY KEY,
    institution_id         INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    academic_term_id       INTEGER REFERENCES academic_terms(id) ON DELETE SET NULL,
    course_id              INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    title                  VARCHAR(160) NOT NULL,
    instructions           TEXT NOT NULL DEFAULT '',
    assignment_type        VARCHAR(24) NOT NULL DEFAULT 'homework'
                               CHECK (assignment_type IN ('homework', 'assignment', 'project', 'worksheet')),
    audience_type          VARCHAR(24) NOT NULL DEFAULT 'sections'
                               CHECK (audience_type IN ('sections', 'grades', 'individuals')),
    due_at                 TIMESTAMPTZ NOT NULL,
    -- The author's UTC offset when the due time was set, which alerts word it in
    utc_offset_minutes     SMALLINT NOT NULL DEFAULT 0 CHECK (utc_offset_minutes BETWEEN -840 AND 840),
    allow_late_submissions BOOLEAN NOT NULL DEFAULT TRUE,
    late_cutoff_at         TIMESTAMPTZ CHECK (late_cutoff_at IS NULL OR late_cutoff_at >= due_at),
    submission_mode        VARCHAR(24) NOT NULL DEFAULT 'file_or_text'
                               CHECK (submission_mode IN ('file_or_text', 'file_only', 'text_only', 'no_submission')),
    max_marks              NUMERIC(6,2) CHECK (max_marks IS NULL OR (max_marks > 0 AND max_marks <= 1000)),
    status                 VARCHAR(20) NOT NULL DEFAULT 'published'
                               CHECK (status IN ('draft', 'published', 'closed', 'archived')),
    published_at           TIMESTAMPTZ,
    created_by_user_id     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_homework_assignments_id_inst UNIQUE (id, institution_id),
    -- A cutoff only means something when late work is taken
    CONSTRAINT chk_homework_assignments_cutoff CHECK (allow_late_submissions OR late_cutoff_at IS NULL)
);
-- The board, newest due first; by status, course and author
CREATE INDEX IF NOT EXISTS idx_homework_assignments_inst_due
    ON homework_assignments (institution_id, due_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_homework_assignments_inst_status_due
    ON homework_assignments (institution_id, status, due_at ASC, id ASC);
CREATE INDEX IF NOT EXISTS idx_homework_assignments_inst_course
    ON homework_assignments (institution_id, course_id, due_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_homework_assignments_inst_creator
    ON homework_assignments (institution_id, created_by_user_id, due_at DESC, id DESC);

-- Who an assignment is for: a few selectors, never a row per learner
CREATE TABLE IF NOT EXISTS homework_assignment_targets (
    id             BIGSERIAL PRIMARY KEY,
    assignment_id  BIGINT NOT NULL,
    institution_id INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    target_type    VARCHAR(16) NOT NULL CHECK (target_type IN ('grade', 'section', 'student')),
    target_id      BIGINT NOT NULL,
    UNIQUE (assignment_id, target_type, target_id),
    FOREIGN KEY (assignment_id, institution_id)
        REFERENCES homework_assignments (id, institution_id) ON DELETE CASCADE
);
-- Whether an assignment is for a grade, section or learner
CREATE INDEX IF NOT EXISTS idx_homework_targets_lookup
    ON homework_assignment_targets (institution_id, target_type, target_id, assignment_id);

-- A teacher's files and links. A file's row is never deleted while anything
-- references it (NO ACTION: an institution's cascade still clears both).
CREATE TABLE IF NOT EXISTS homework_assignment_attachments (
    id              BIGSERIAL PRIMARY KEY,
    assignment_id   BIGINT NOT NULL,
    institution_id  INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    file_object_id  BIGINT,
    attachment_type VARCHAR(16) NOT NULL CHECK (attachment_type IN ('file', 'link')),
    label           VARCHAR(160) NOT NULL DEFAULT '',
    external_url    VARCHAR(500) NOT NULL DEFAULT '',
    sort_order      INTEGER NOT NULL DEFAULT 1,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (assignment_id, institution_id)
        REFERENCES homework_assignments (id, institution_id) ON DELETE CASCADE,
    FOREIGN KEY (file_object_id, institution_id)
        REFERENCES file_objects (id, institution_id),
    CONSTRAINT chk_homework_assignment_attachment_kind CHECK (
        (attachment_type = 'file' AND file_object_id IS NOT NULL AND external_url = '')
        OR (attachment_type = 'link' AND file_object_id IS NULL AND external_url <> '')
    )
);
CREATE INDEX IF NOT EXISTS idx_homework_assignment_attachments_assignment
    ON homework_assignment_attachments (institution_id, assignment_id, sort_order, id);
CREATE INDEX IF NOT EXISTS idx_homework_assignment_attachments_file
    ON homework_assignment_attachments (file_object_id) WHERE file_object_id IS NOT NULL;

-- One learner's work on one assignment: written when the learner first
-- saves or submits, so an assignment for a whole grade writes nothing more.
--
-- Its learner and assignment keys are checked at commit (DEFERRABLE): one
-- statement deleting accounts both nulls a row's account columns (twice,
-- the learner's and the grader's) and deletes the row through its learner,
-- and an immediate check of the nulled row, run between the two, would
-- find its learner already gone.
CREATE TABLE IF NOT EXISTS homework_submissions (
    id                   BIGSERIAL PRIMARY KEY,
    institution_id       INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    assignment_id        BIGINT NOT NULL,
    student_id           BIGINT NOT NULL REFERENCES students(id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    submitted_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    status               VARCHAR(24) NOT NULL DEFAULT 'submitted'
                             CHECK (status IN ('draft', 'submitted', 'resubmitted', 'returned', 'graded')),
    text_response        TEXT NOT NULL DEFAULT '',
    submitted_at         TIMESTAMPTZ,
    is_late              BOOLEAN NOT NULL DEFAULT FALSE,
    marks_awarded        NUMERIC(6,2) CHECK (marks_awarded IS NULL OR marks_awarded >= 0),
    teacher_feedback     TEXT NOT NULL DEFAULT '',
    graded_by_user_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    graded_at            TIMESTAMPTZ,
    -- times handed in: none for a draft
    attempt_count        INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_homework_submissions_id_inst UNIQUE (id, institution_id),
    CONSTRAINT uq_homework_submission_student UNIQUE (assignment_id, student_id),
    FOREIGN KEY (assignment_id, institution_id)
        REFERENCES homework_assignments (id, institution_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    -- Anything past a draft was handed in, at some time
    CONSTRAINT chk_homework_submissions_submitted CHECK (
        status = 'draft' OR (submitted_at IS NOT NULL AND attempt_count >= 1)
    )
);
-- An assignment's submissions by state (the roster, the grading queue)
CREATE INDEX IF NOT EXISTS idx_homework_submissions_inst_assignment
    ON homework_submissions (institution_id, assignment_id, status, submitted_at DESC);
-- A learner's work
CREATE INDEX IF NOT EXISTS idx_homework_submissions_inst_student
    ON homework_submissions (institution_id, student_id, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS homework_submission_attachments (
    id              BIGSERIAL PRIMARY KEY,
    submission_id   BIGINT NOT NULL,
    institution_id  INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    file_object_id  BIGINT,
    attachment_type VARCHAR(16) NOT NULL CHECK (attachment_type IN ('file', 'link')),
    label           VARCHAR(160) NOT NULL DEFAULT '',
    external_url    VARCHAR(500) NOT NULL DEFAULT '',
    sort_order      INTEGER NOT NULL DEFAULT 1,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (submission_id, institution_id)
        REFERENCES homework_submissions (id, institution_id) ON DELETE CASCADE,
    FOREIGN KEY (file_object_id, institution_id)
        REFERENCES file_objects (id, institution_id),
    CONSTRAINT chk_homework_submission_attachment_kind CHECK (
        (attachment_type = 'file' AND file_object_id IS NOT NULL AND external_url = '')
        OR (attachment_type = 'link' AND file_object_id IS NULL AND external_url <> '')
    )
);
CREATE INDEX IF NOT EXISTS idx_homework_submission_attachments_submission
    ON homework_submission_attachments (institution_id, submission_id, sort_order, id);
CREATE INDEX IF NOT EXISTS idx_homework_submission_attachments_file
    ON homework_submission_attachments (file_object_id) WHERE file_object_id IS NOT NULL;

-- Notes, slides, readings, links and past papers shared with learners
CREATE TABLE IF NOT EXISTS learning_resources (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    academic_term_id   INTEGER REFERENCES academic_terms(id) ON DELETE SET NULL,
    course_id          INTEGER REFERENCES courses(id) ON DELETE SET NULL,
    title              VARCHAR(160) NOT NULL,
    description        TEXT NOT NULL DEFAULT '',
    resource_type      VARCHAR(24) NOT NULL DEFAULT 'notes'
                           CHECK (resource_type IN ('notes', 'slides', 'worksheet', 'reading', 'video_link',
                                                    'reference_link', 'past_paper', 'other')),
    audience_type      VARCHAR(24) NOT NULL DEFAULT 'sections'
                           CHECK (audience_type IN ('school', 'grades', 'sections', 'individuals')),
    file_object_id     BIGINT,
    external_url       VARCHAR(500) NOT NULL DEFAULT '',
    pinned             BOOLEAN NOT NULL DEFAULT FALSE,
    status             VARCHAR(16) NOT NULL DEFAULT 'published'
                           CHECK (status IN ('draft', 'published', 'archived')),
    created_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_learning_resources_id_inst UNIQUE (id, institution_id),
    -- A resource's file is never deleted while it references it (see the
    -- attachments above); SET NULL would break the CHECK below
    FOREIGN KEY (file_object_id, institution_id)
        REFERENCES file_objects (id, institution_id),
    CONSTRAINT chk_learning_resources_content CHECK (file_object_id IS NOT NULL OR external_url <> '')
);
-- The library: pinned first, newest first
CREATE INDEX IF NOT EXISTS idx_learning_resources_inst_published
    ON learning_resources (institution_id, pinned DESC, created_at DESC, id DESC)
    WHERE status = 'published';
CREATE INDEX IF NOT EXISTS idx_learning_resources_inst_course
    ON learning_resources (institution_id, course_id, created_at DESC);
-- The board of every status, and an author's own
CREATE INDEX IF NOT EXISTS idx_learning_resources_inst_board
    ON learning_resources (institution_id, pinned DESC, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_learning_resources_inst_creator
    ON learning_resources (institution_id, created_by_user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS learning_resource_targets (
    id             BIGSERIAL PRIMARY KEY,
    resource_id    BIGINT NOT NULL,
    institution_id INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    target_type    VARCHAR(16) NOT NULL CHECK (target_type IN ('grade', 'section', 'student')),
    target_id      BIGINT NOT NULL,
    UNIQUE (resource_id, target_type, target_id),
    FOREIGN KEY (resource_id, institution_id)
        REFERENCES learning_resources (id, institution_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_learning_resource_targets_lookup
    ON learning_resource_targets (institution_id, target_type, target_id, resource_id);

-- Each institution sees its own rows only (as migration 00013), and the API's
-- role reads and writes them (00013's default privileges cover tables the
-- schema owner creates; granted here too for any other owner)
-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'file_objects', 'homework_assignments', 'homework_assignment_targets',
        'homework_assignment_attachments', 'homework_submissions', 'homework_submission_attachments',
        'learning_resources', 'learning_resource_targets'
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
            EXECUTE format('GRANT USAGE, SELECT ON SEQUENCE %I TO crm_app', t || '_id_seq');
        END IF;
    END LOOP;
END $$;
-- +goose StatementEnd

-- The permissions (rbac.Catalog; startup seeding upserts the same rows)
INSERT INTO permissions (id, name, description, category) VALUES
    ('homework.self', 'My Homework & Resources', 'See homework set for you or your linked ward, its feedback and marks, and the learning resources shared with you.', 'Homework & Resources'),
    ('homework.submit', 'Submit Homework & Assignments', 'Hand in your own homework and assignments, with files, links or a written response.', 'Homework & Resources'),
    ('homework.view', 'View Homework & Submissions', 'Browse the institution''s homework board and learning resource library.', 'Homework & Resources'),
    ('homework.teach', 'Manage Course Homework & Resources', 'Set homework and share resources with the sections and students you teach, and review and grade their submissions.', 'Homework & Resources'),
    ('homework.manage', 'Manage All Homework & Resources', 'Set homework and share resources with any grade, section or student, and change, grade or delete anyone''s.', 'Homework & Resources')
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category;

-- The standard roles get them as freshly registered institutions' do
-- (role.DefaultInitialRoles); custom roles are left as their institution set
-- them. Guardians read their wards' work but never submit it.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, g.permission_id
FROM roles r
JOIN (VALUES
    ('admin', 'homework.self'),
    ('admin', 'homework.view'),
    ('admin', 'homework.manage'),
    ('staff', 'homework.view'),
    ('staff', 'homework.manage'),
    ('exam_coordinator', 'homework.view'),
    ('teacher', 'homework.self'),
    ('teacher', 'homework.view'),
    ('teacher', 'homework.teach'),
    ('student', 'homework.self'),
    ('student', 'homework.submit'),
    ('parent', 'homework.self')
) AS g(slug, permission_id) ON g.slug = r.slug
ON CONFLICT DO NOTHING;

-- +goose Down

-- Alerts raised for homework and resources lead nowhere once the page is gone
UPDATE announcements
SET status = 'archived'
WHERE dedupe_key LIKE 'homework\_%' OR dedupe_key LIKE 'learning\_resource:%';

-- Every grant of them goes too (role_permissions cascades)
DELETE FROM permissions WHERE id IN ('homework.self', 'homework.submit', 'homework.view', 'homework.teach', 'homework.manage');

DROP TABLE IF EXISTS learning_resource_targets;
DROP TABLE IF EXISTS learning_resources;
DROP TABLE IF EXISTS homework_submission_attachments;
DROP TABLE IF EXISTS homework_submissions;
DROP TABLE IF EXISTS homework_assignment_attachments;
DROP TABLE IF EXISTS homework_assignment_targets;
DROP TABLE IF EXISTS homework_assignments;
DROP TABLE IF EXISTS file_objects;
