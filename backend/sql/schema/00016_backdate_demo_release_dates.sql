-- +goose Up

-- The demo seeder used to stamp its historical assessments as released, and
-- their results as graded, at the moment it ran, so every past demo result read
-- as new. Backdate them to the day after each assessment was held, as the
-- seeder now does, on the demo institutions only.
UPDATE assessments a
SET results_released_at = LEAST((a.assessment_date::TIMESTAMPTZ + INTERVAL '1 day'), NOW())
FROM institutions i
WHERE a.institution_id = i.id
  AND i.domain IN ('northgate.edu', 'beacon.edu')
  AND a.status = 'completed'
  AND a.title IN ('Unit Test 1', 'Midterm Exam', 'Unit Test 2', 'Final Assessment')
  AND a.results_released_at > (a.assessment_date::TIMESTAMPTZ + INTERVAL '2 days');

UPDATE assessment_results ar
SET updated_at = a.results_released_at
FROM assessments a
JOIN institutions i ON a.institution_id = i.id
WHERE ar.assessment_id = a.id
  AND i.domain IN ('northgate.edu', 'beacon.edu')
  AND a.title IN ('Unit Test 1', 'Midterm Exam', 'Unit Test 2', 'Final Assessment')
  AND ar.updated_at > a.results_released_at + INTERVAL '1 day';

-- +goose Down
-- No-op: historical demo timestamps should not be reset to NOW().
SELECT 1;
