-- +goose Up

-- Announcements and notifications (package announcements).
--
-- A broadcast is one row of announcements, however many people it reaches,
-- with the few selectors it is addressed by (announcement_targets): grades,
-- sections, roles, students or accounts. Who receives it is worked out when
-- they read, from their own enrolment, wards and role, so publishing to a
-- whole school writes two rows, not one per recipient.
--
-- What each account has read is kept sparsely: a notification_receipts row
-- only once it reads or dismisses one item, and a per-account watermark
-- (notification_watermarks.read_all_before) for "mark all as read", which
-- marks every item published up to it read in one write.
--
-- Scheduling needs no worker: a published row goes live when its publish_at
-- passes and leaves feeds when its expires_at does, on every replica alike.

CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE IF NOT EXISTS announcements (
    id              BIGSERIAL PRIMARY KEY,
    institution_id  INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    author_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    kind            VARCHAR(24) NOT NULL DEFAULT 'announcement'
                        CHECK (kind IN ('announcement', 'result_release', 'attendance_alert', 'system')),
    category        VARCHAR(32) NOT NULL DEFAULT 'general'
                        CHECK (category IN ('general', 'academic', 'exam', 'attendance', 'event', 'urgent')),
    priority        VARCHAR(16) NOT NULL DEFAULT 'normal'
                        CHECK (priority IN ('normal', 'important', 'urgent')),
    title           VARCHAR(160) NOT NULL,
    body            TEXT NOT NULL,
    audience_type   VARCHAR(24) NOT NULL
                        CHECK (audience_type IN ('school', 'roles', 'grades', 'sections', 'individuals')),
    recipient_group VARCHAR(24) NOT NULL DEFAULT 'students_and_parents'
                        CHECK (recipient_group IN ('students_and_parents', 'students', 'parents', 'all')),
    pinned          BOOLEAN NOT NULL DEFAULT FALSE,
    status          VARCHAR(16) NOT NULL DEFAULT 'published'
                        CHECK (status IN ('draft', 'published', 'archived')),
    publish_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at      TIMESTAMPTZ,
    archived_at     TIMESTAMPTZ,
    link_path       VARCHAR(255) NOT NULL DEFAULT '',
    dedupe_key      VARCHAR(120) NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (expires_at IS NULL OR expires_at > publish_at),
    -- Grades and sections reach learners and their guardians; roles reach the
    -- accounts holding them; a school or a list of people may reach anyone
    CONSTRAINT chk_announcements_audience_recipients CHECK (
        (audience_type IN ('grades', 'sections') AND recipient_group IN ('students_and_parents', 'students', 'parents'))
        OR (audience_type = 'roles' AND recipient_group = 'all')
        OR audience_type IN ('school', 'individuals')
    ),
    -- What the composite foreign keys below reference
    CONSTRAINT uq_announcements_id_institution UNIQUE (id, institution_id)
);

-- A selector's institution is its announcement's: the composite key refuses a
-- row hung off another institution's announcement even where RLS is bypassed
CREATE TABLE IF NOT EXISTS announcement_targets (
    id              BIGSERIAL PRIMARY KEY,
    announcement_id BIGINT NOT NULL,
    institution_id  INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    target_type     VARCHAR(16) NOT NULL CHECK (target_type IN ('grade', 'section', 'role', 'student', 'user')),
    target_id       BIGINT NOT NULL,
    UNIQUE (announcement_id, target_type, target_id),
    FOREIGN KEY (announcement_id, institution_id)
        REFERENCES announcements (id, institution_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS notification_receipts (
    announcement_id BIGINT NOT NULL,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    institution_id  INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    read_at         TIMESTAMPTZ,
    dismissed_at    TIMESTAMPTZ,
    PRIMARY KEY (announcement_id, user_id),
    FOREIGN KEY (announcement_id, institution_id)
        REFERENCES announcements (id, institution_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS notification_watermarks (
    institution_id  INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    read_all_before TIMESTAMPTZ NOT NULL DEFAULT '1970-01-01T00:00:00Z',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (institution_id, user_id)
);

-- An account's feed: pinned first, then newest, read in order and cut on the
-- (pinned, publish_at, id) keyset
CREATE INDEX IF NOT EXISTS idx_announcements_inst_active_feed
    ON announcements (institution_id, pinned DESC, publish_at DESC, id DESC)
    WHERE status = 'published';
-- The bell: published since the account's watermark, newest first
CREATE INDEX IF NOT EXISTS idx_announcements_inst_unread_pub
    ON announcements (institution_id, publish_at DESC, id DESC)
    WHERE status = 'published';
-- The school-wide part of every account's feed. Everything else an account
-- receives is found from its selectors (idx_announcement_targets_lookup), so
-- a feed never reads the institution's other accounts' alerts
CREATE INDEX IF NOT EXISTS idx_announcements_inst_school_feed
    ON announcements (institution_id, publish_at DESC, id DESC)
    WHERE status = 'published' AND audience_type = 'school';
-- The broadcast studio's list
CREATE INDEX IF NOT EXISTS idx_announcements_inst_mgmt
    ON announcements (institution_id, kind, status, created_at DESC, id DESC);
-- One automated alert per event (a result release, a day's absence)
CREATE UNIQUE INDEX IF NOT EXISTS uq_announcements_inst_dedupe
    ON announcements (institution_id, dedupe_key)
    WHERE dedupe_key <> '';
-- Searching titles and bodies (|| is immutable; concat() is not indexable)
CREATE INDEX IF NOT EXISTS idx_announcements_search_trgm
    ON announcements USING gin ((title || ' ' || body) gin_trgm_ops);

-- Whether an announcement is addressed to a grade, section, role or person
CREATE INDEX IF NOT EXISTS idx_announcement_targets_lookup
    ON announcement_targets (institution_id, target_type, target_id, announcement_id);
-- An announcement's selectors (the composite key's referencing side too)
CREATE INDEX IF NOT EXISTS idx_announcement_targets_ann
    ON announcement_targets (announcement_id);

CREATE INDEX IF NOT EXISTS idx_notification_receipts_inst_user
    ON notification_receipts (institution_id, user_id, announcement_id);
-- How many have read one announcement
CREATE INDEX IF NOT EXISTS idx_notification_receipts_ann_read
    ON notification_receipts (announcement_id)
    WHERE read_at IS NOT NULL;

-- Each institution sees its own rows only (as migration 00013)
-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY['announcements', 'announcement_targets', 'notification_receipts', 'notification_watermarks'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', t);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I
                USING (app_rls_bypass() OR institution_id = app_current_institution_id())
                WITH CHECK (app_rls_bypass() OR institution_id = app_current_institution_id())',
            t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- The permissions (rbac.Catalog; startup seeding upserts the same rows)
INSERT INTO permissions (id, name, description, category) VALUES
    ('announcements.read', 'Read Announcements & Notifications', 'Receive and view targeted institutional announcements and notifications.', 'Announcements'),
    ('announcements.send', 'Send Targeted Announcements', 'Broadcast announcements to students and parents in the sections you teach.', 'Announcements'),
    ('announcements.manage', 'Manage Institutional Broadcasts', 'Publish, schedule, pin, edit and archive school-wide, grade, section, role and individual announcements.', 'Announcements')
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category;

-- The standard roles get them as freshly registered institutions' do
-- (role.DefaultInitialRoles); custom roles are left as their institution set them
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, g.permission_id
FROM roles r
JOIN (VALUES
    ('admin', 'announcements.read'),
    ('admin', 'announcements.manage'),
    ('staff', 'announcements.read'),
    ('staff', 'announcements.manage'),
    ('exam_coordinator', 'announcements.read'),
    ('exam_coordinator', 'announcements.manage'),
    ('teacher', 'announcements.read'),
    ('teacher', 'announcements.send'),
    ('student', 'announcements.read'),
    ('parent', 'announcements.read')
) AS g(slug, permission_id) ON g.slug = r.slug
ON CONFLICT DO NOTHING;

-- +goose Down

-- Every grant of them goes too (role_permissions cascades)
DELETE FROM permissions WHERE id IN ('announcements.read', 'announcements.send', 'announcements.manage');

DROP TABLE IF EXISTS notification_watermarks;
DROP TABLE IF EXISTS notification_receipts;
DROP TABLE IF EXISTS announcement_targets;
DROP TABLE IF EXISTS announcements;
