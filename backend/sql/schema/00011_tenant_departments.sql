-- +goose Up

-- Departments were one global list that every institution shared and could
-- rename or delete for everyone else. Each institution now owns its own.

-- 1. The global name key, and the foreign keys into departments, go first so
-- each institution can hold its own copy of a name. They are found by what
-- they are rather than by name: databases that predate the consolidated schema
-- carry them under older names (role_categories_name_key,
-- roles_new_department_name_fkey). They are all re-created below.
-- +goose StatementBegin
DO $$
DECLARE
    c RECORD;
BEGIN
    FOR c IN
        SELECT conrelid::regclass AS tbl, conname
        FROM pg_constraint
        WHERE contype = 'f'
          AND confrelid = 'departments'::regclass
          AND conrelid IN ('roles'::regclass, 'courses'::regclass, 'staff_profiles'::regclass)
    LOOP
        EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', c.tbl, c.conname);
    END LOOP;

    FOR c IN
        SELECT con.conname
        FROM pg_constraint con
        WHERE con.contype = 'u'
          AND con.conrelid = 'departments'::regclass
          AND con.conkey = ARRAY[(
              SELECT attnum FROM pg_attribute
              WHERE attrelid = 'departments'::regclass AND attname = 'name'
          )]::int2[]
    LOOP
        EXECUTE format('ALTER TABLE departments DROP CONSTRAINT %I', c.conname);
    END LOOP;
END $$;
-- +goose StatementEnd

ALTER TABLE departments ADD COLUMN IF NOT EXISTS institution_id INTEGER REFERENCES institutions(id) ON DELETE CASCADE;

-- 2. Every institution gets a copy of every global department.
INSERT INTO departments (institution_id, name, created_at)
SELECT i.id, d.name, d.created_at
FROM departments d
CROSS JOIN institutions i
WHERE d.institution_id IS NULL;

-- 3. Courses and staff move to their own institution's copy.
UPDATE courses c
SET department_id = nd.id
FROM departments od, departments nd
WHERE c.department_id = od.id
  AND od.institution_id IS NULL
  AND nd.institution_id = c.institution_id
  AND nd.name = od.name;

UPDATE staff_profiles sp
SET department_id = nd.id
FROM departments od, departments nd
WHERE sp.department_id = od.id
  AND od.institution_id IS NULL
  AND nd.institution_id = sp.institution_id
  AND nd.name = od.name;

-- 4. Nothing refers to the global rows any more.
DELETE FROM departments WHERE institution_id IS NULL;

ALTER TABLE departments ALTER COLUMN institution_id SET NOT NULL;
ALTER TABLE departments ADD CONSTRAINT uq_departments_institution_name UNIQUE (institution_id, name);
-- Target of the composite keys below, so a record can only name its own institution's department
ALTER TABLE departments ADD CONSTRAINT uq_departments_institution_id UNIQUE (institution_id, id);

-- 5. A role's department is one of its own institution's. Renames cascade;
-- deleting a department clears only the name (institution_id stays).
ALTER TABLE roles
    ADD CONSTRAINT fk_roles_department
    FOREIGN KEY (institution_id, department_name)
    REFERENCES departments (institution_id, name)
    ON UPDATE CASCADE ON DELETE SET NULL (department_name);

-- 6. Likewise courses and staff can no longer point at another institution's department.
ALTER TABLE courses
    ADD CONSTRAINT fk_courses_department
    FOREIGN KEY (institution_id, department_id)
    REFERENCES departments (institution_id, id)
    ON DELETE SET NULL (department_id);

ALTER TABLE staff_profiles
    ADD CONSTRAINT fk_staff_profiles_department
    FOREIGN KEY (institution_id, department_id)
    REFERENCES departments (institution_id, id)
    ON DELETE SET NULL (department_id);

-- Cascades from departments look roles and courses up by these keys
DROP INDEX IF EXISTS idx_roles_department;
CREATE INDEX IF NOT EXISTS idx_roles_institution_department ON roles (institution_id, department_name);
CREATE INDEX IF NOT EXISTS idx_courses_institution_department ON courses (institution_id, department_id);

-- +goose Down

DROP INDEX IF EXISTS idx_courses_institution_department;
DROP INDEX IF EXISTS idx_roles_institution_department;
CREATE INDEX IF NOT EXISTS idx_roles_department ON roles (department_name);

ALTER TABLE staff_profiles DROP CONSTRAINT IF EXISTS fk_staff_profiles_department;
ALTER TABLE courses DROP CONSTRAINT IF EXISTS fk_courses_department;
ALTER TABLE roles DROP CONSTRAINT IF EXISTS fk_roles_department;
ALTER TABLE departments DROP CONSTRAINT IF EXISTS uq_departments_institution_id;
ALTER TABLE departments DROP CONSTRAINT IF EXISTS uq_departments_institution_name;

-- Collapse each name back onto one global row (its oldest copy)
CREATE TEMP TABLE department_keep ON COMMIT DROP AS
SELECT name, MIN(id) AS keep_id FROM departments GROUP BY name;

UPDATE courses c SET department_id = k.keep_id
FROM departments d JOIN department_keep k ON k.name = d.name
WHERE c.department_id = d.id;

UPDATE staff_profiles sp SET department_id = k.keep_id
FROM departments d JOIN department_keep k ON k.name = d.name
WHERE sp.department_id = d.id;

DELETE FROM departments d USING department_keep k
WHERE d.name = k.name AND d.id <> k.keep_id;

ALTER TABLE departments DROP COLUMN institution_id;
ALTER TABLE departments ADD CONSTRAINT departments_name_key UNIQUE (name);

ALTER TABLE roles
    ADD CONSTRAINT roles_department_name_fkey
    FOREIGN KEY (department_name) REFERENCES departments(name) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE courses
    ADD CONSTRAINT courses_department_id_fkey
    FOREIGN KEY (department_id) REFERENCES departments(id) ON DELETE SET NULL;
ALTER TABLE staff_profiles
    ADD CONSTRAINT staff_profiles_department_id_fkey
    FOREIGN KEY (department_id) REFERENCES departments(id) ON DELETE SET NULL;
