-- +goose Up

-- 1. A result's marks never exceed its assessment's total, and the assessment is
-- of the result's institution. The assessment row is share-locked so a
-- concurrent change of its total waits for the result to be written.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION trg_check_marks_within_total()
RETURNS TRIGGER AS $$
DECLARE
    v_total_marks NUMERIC(5,2);
BEGIN
    SELECT total_marks INTO v_total_marks
    FROM assessments
    WHERE id = NEW.assessment_id AND institution_id = NEW.institution_id
    FOR SHARE;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'assessment % does not exist in institution %', NEW.assessment_id, NEW.institution_id
            USING ERRCODE = 'foreign_key_violation';
    END IF;

    IF NEW.marks_obtained IS NOT NULL AND NEW.marks_obtained > v_total_marks THEN
        RAISE EXCEPTION 'marks_obtained (%) exceeds total_marks (%) for assessment %',
            NEW.marks_obtained, v_total_marks, NEW.assessment_id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS trg_assessment_results_marks_limit ON assessment_results;
CREATE TRIGGER trg_assessment_results_marks_limit
BEFORE INSERT OR UPDATE OF marks_obtained, assessment_id, institution_id ON assessment_results
FOR EACH ROW
EXECUTE FUNCTION trg_check_marks_within_total();

-- 2. Nor can an assessment's total be lowered below marks already recorded
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION trg_check_total_covers_marks()
RETURNS TRIGGER AS $$
DECLARE
    v_max_marks NUMERIC(5,2);
BEGIN
    IF NEW.total_marks < OLD.total_marks THEN
        SELECT MAX(marks_obtained) INTO v_max_marks
        FROM assessment_results
        WHERE assessment_id = NEW.id;

        IF v_max_marks > NEW.total_marks THEN
            RAISE EXCEPTION 'total_marks (%) is below recorded marks (%) for assessment %',
                NEW.total_marks, v_max_marks, NEW.id
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS trg_assessments_total_covers_marks ON assessments;
CREATE TRIGGER trg_assessments_total_covers_marks
BEFORE UPDATE OF total_marks ON assessments
FOR EACH ROW
EXECUTE FUNCTION trg_check_total_covers_marks();

-- 3. Deleting a section or course no longer silently takes its assessments and
-- results with it. NO ACTION rather than RESTRICT: the check runs at the end of
-- the statement, so deleting a whole institution, term or grade (which cascade
-- to the assessments too) still works, while deleting just the section or
-- course is refused.
ALTER TABLE assessments DROP CONSTRAINT IF EXISTS assessments_section_id_fkey;
ALTER TABLE assessments
    ADD CONSTRAINT assessments_section_id_fkey
    FOREIGN KEY (section_id) REFERENCES classes(id) ON DELETE NO ACTION;

ALTER TABLE assessments DROP CONSTRAINT IF EXISTS assessments_course_id_fkey;
ALTER TABLE assessments
    ADD CONSTRAINT assessments_course_id_fkey
    FOREIGN KEY (course_id) REFERENCES courses(id) ON DELETE NO ACTION;

-- 4. Assessments of a term by status. (Results are already indexed on
-- (institution_id, assessment_id, student_id) by uq_assessment_student.)
CREATE INDEX IF NOT EXISTS idx_assessments_status_lookup
ON assessments (institution_id, academic_term_id, status);

-- +goose Down
DROP INDEX IF EXISTS idx_assessments_status_lookup;

ALTER TABLE assessments DROP CONSTRAINT IF EXISTS assessments_course_id_fkey;
ALTER TABLE assessments
    ADD CONSTRAINT assessments_course_id_fkey
    FOREIGN KEY (course_id) REFERENCES courses(id) ON DELETE CASCADE;

ALTER TABLE assessments DROP CONSTRAINT IF EXISTS assessments_section_id_fkey;
ALTER TABLE assessments
    ADD CONSTRAINT assessments_section_id_fkey
    FOREIGN KEY (section_id) REFERENCES classes(id) ON DELETE CASCADE;

DROP TRIGGER IF EXISTS trg_assessments_total_covers_marks ON assessments;
DROP FUNCTION IF EXISTS trg_check_total_covers_marks();
DROP TRIGGER IF EXISTS trg_assessment_results_marks_limit ON assessment_results;
DROP FUNCTION IF EXISTS trg_check_marks_within_total();
