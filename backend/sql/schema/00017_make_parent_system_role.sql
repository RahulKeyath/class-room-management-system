-- +goose Up

-- Protect the canonical parent role from deletion or deactivation across
-- existing institutions, matching DefaultInitialRoles.
UPDATE roles
SET is_system = TRUE,
    status = 'active',
    updated_at = NOW()
WHERE slug = 'parent';

-- Repair any guardian/parent accounts created without role_id while parent
-- was missing, if the parent role exists for that institution.
UPDATE users u
SET role_id = r.id
FROM roles r
WHERE u.institution_id = r.institution_id
  AND u.role = 'parent'
  AND u.role_id IS NULL
  AND r.slug = 'parent';

-- +goose Down
UPDATE roles
SET is_system = FALSE,
    status = 'inactive',
    updated_at = NOW()
WHERE slug = 'parent';
