-- +goose Up

-- The syllabus engine separates the curriculum blueprint from its delivery.
--
-- An administrator defines a blueprint once per (term, grade, course): ordered
-- chapters (syllabus_units) holding ordered topics (syllabus_topics), each with
-- a weight in periods. Every section of that grade and term shares it, so a
-- change reaches all of them at once.
--
-- Delivery is tracked per section, never per student: a row of
-- syllabus_topic_progress says a section has covered a topic. That is
-- O(sections x topics) rows rather than O(students x topics), and enrolling or
-- transferring students needs no backfill: a student reads their section's.

-- 1. Chapters of a course's curriculum for one grade in one term
CREATE TABLE IF NOT EXISTS syllabus_units (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    academic_term_id   INTEGER NOT NULL REFERENCES academic_terms(id) ON DELETE CASCADE,
    grade_id           INTEGER NOT NULL REFERENCES grades(id) ON DELETE CASCADE,
    course_id          INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    title              VARCHAR(150) NOT NULL,
    description        TEXT NOT NULL DEFAULT '',
    sort_order         INTEGER NOT NULL DEFAULT 1 CHECK (sort_order >= 1),
    created_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_syllabus_units_scope
ON syllabus_units (institution_id, academic_term_id, grade_id, course_id, sort_order, id);

-- 2. Topics (portions) of a chapter, weighted by the periods they take
CREATE TABLE IF NOT EXISTS syllabus_topics (
    id                BIGSERIAL PRIMARY KEY,
    institution_id    INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    unit_id           BIGINT NOT NULL REFERENCES syllabus_units(id) ON DELETE CASCADE,
    title             VARCHAR(200) NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    sort_order        INTEGER NOT NULL DEFAULT 1 CHECK (sort_order >= 1),
    estimated_periods INTEGER NOT NULL DEFAULT 1 CHECK (estimated_periods >= 1 AND estimated_periods <= 50),
    target_date       DATE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_syllabus_topics_unit
ON syllabus_topics (institution_id, unit_id, sort_order, id);

-- 3. A section's delivery of a topic: O(sections x topics), never per student
CREATE TABLE IF NOT EXISTS syllabus_topic_progress (
    id                   BIGSERIAL PRIMARY KEY,
    institution_id       INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    section_id           BIGINT NOT NULL REFERENCES classes(id) ON DELETE CASCADE,
    topic_id             BIGINT NOT NULL REFERENCES syllabus_topics(id) ON DELETE CASCADE,
    is_completed         BOOLEAN NOT NULL DEFAULT FALSE,
    completed_at         TIMESTAMPTZ,
    completed_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    remarks              TEXT NOT NULL DEFAULT '',
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_syllabus_progress_section_topic UNIQUE (section_id, topic_id)
);

-- Covering index for a section's progress, joined at high tenant and section counts
CREATE INDEX IF NOT EXISTS idx_syllabus_progress_inst_section
ON syllabus_topic_progress (institution_id, section_id)
INCLUDE (topic_id, is_completed, completed_at);

-- How many sections have covered a topic, and the cascade when it is deleted
CREATE INDEX IF NOT EXISTS idx_syllabus_progress_topic
ON syllabus_topic_progress (topic_id);

-- 4. Row-level security: each institution sees only its own rows (see 00013)
-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'syllabus_units', 'syllabus_topics', 'syllabus_topic_progress'
    ] LOOP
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

-- The default privileges of 00013 cover tables the migrating role creates;
-- these grants also cover a database where another role ran this migration.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON syllabus_units, syllabus_topics, syllabus_topic_progress TO crm_app;
        GRANT USAGE, SELECT ON SEQUENCE syllabus_units_id_seq, syllabus_topics_id_seq, syllabus_topic_progress_id_seq TO crm_app;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS syllabus_topic_progress CASCADE;
DROP TABLE IF EXISTS syllabus_topics CASCADE;
DROP TABLE IF EXISTS syllabus_units CASCADE;
