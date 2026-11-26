-- +goose Up

-- 1. An absence can be excused (a medical or approved leave), and an excused
-- absence leaves the assessment out of the student's standing rather than
-- counting it as zero. Only an absence can be excused.
ALTER TABLE assessment_results ADD COLUMN IF NOT EXISTS is_excused BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE assessment_results DROP CONSTRAINT IF EXISTS chk_excused_is_absent;
ALTER TABLE assessment_results
    ADD CONSTRAINT chk_excused_is_absent CHECK (NOT is_excused OR is_absent);

-- 2. An assessment's status now governs who sees its results: a draft is
-- seen by faculty alone; a published one is on students' calendars, but its
-- marks stay hidden from students and parents until it is completed, when
-- its results are released. results_released_at records when that was.
ALTER TABLE assessments ADD COLUMN IF NOT EXISTS results_released_at TIMESTAMPTZ;

-- 3. Until now a published assessment's marks reached students as soon as
-- each was entered. Those whose every student already has a result are
-- released as they stand, dated when they were last graded, so what students
-- have seen stays seen; partly graded ones stay unreleased until the teacher
-- publishes them.
UPDATE assessments a
SET status = 'completed',
    results_released_at = COALESCE(
        (SELECT MAX(ar.updated_at) FROM assessment_results ar WHERE ar.assessment_id = a.id),
        a.updated_at
    )
WHERE a.status IN ('published', 'completed')
  AND a.results_released_at IS NULL
  AND (
      a.status = 'completed'
      OR (
          EXISTS (
              SELECT 1 FROM assessment_results ar
              WHERE ar.assessment_id = a.id AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
          )
          AND NOT EXISTS (
              SELECT 1 FROM students s
              WHERE s.institution_id = a.institution_id
                AND s.enrollment_status = 'active'
                AND (s.section_id = a.section_id OR (a.section_id IS NULL AND s.grade_id = a.grade_id))
                AND NOT EXISTS (
                    SELECT 1 FROM assessment_results ar
                    WHERE ar.assessment_id = a.id AND ar.student_id = s.id
                      AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
                )
          )
      )
  );

-- +goose Down
-- Statuses are left as they are: before this migration published and
-- completed assessments were treated alike.
ALTER TABLE assessments DROP COLUMN IF EXISTS results_released_at;
ALTER TABLE assessment_results DROP CONSTRAINT IF EXISTS chk_excused_is_absent;
ALTER TABLE assessment_results DROP COLUMN IF EXISTS is_excused;
