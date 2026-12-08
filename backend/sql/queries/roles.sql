-- Every role and department query names its institution, which handlers take
-- from the signed-in token and never from the request.

-- name: ListDepartments :many
SELECT id, name FROM departments
WHERE institution_id = $1
ORDER BY id ASC;

-- name: CreateDepartment :one
INSERT INTO departments (institution_id, name) VALUES ($1, $2)
RETURNING id, name;

-- Seeding and role writes make sure a department exists before naming it
-- name: EnsureDepartment :exec
INSERT INTO departments (institution_id, name) VALUES ($1, $2)
ON CONFLICT (institution_id, name) DO NOTHING;

-- Roles follow through ON UPDATE CASCADE
-- name: RenameDepartment :one
UPDATE departments SET name = sqlc.arg(new_name)
WHERE institution_id = sqlc.arg(institution_id) AND name = sqlc.arg(old_name)
RETURNING id, name;

-- Staff accounts show their department's name, which is kept in step on a rename
-- name: RenameStaffAccountDepartment :exec
UPDATE users u SET department = sqlc.arg(new_name)
FROM staff_profiles sp
WHERE sp.user_id = u.id
  AND sp.institution_id = sqlc.arg(institution_id)
  AND sp.department_id = sqlc.arg(department_id)
  AND u.institution_id = sqlc.arg(institution_id);

-- name: ReassignRolesDepartment :execrows
UPDATE roles SET department_name = sqlc.arg(new_name), updated_at = NOW()
WHERE institution_id = sqlc.arg(institution_id) AND department_name = sqlc.arg(old_name);

-- name: DeleteDepartment :execrows
DELETE FROM departments WHERE institution_id = $1 AND name = $2;

-- name: ListPermissions :many
SELECT id, name, description, category FROM permissions ORDER BY category ASC, id ASC;

-- name: ListPermissionIDs :many
SELECT id FROM permissions WHERE id = ANY(sqlc.arg(ids)::TEXT[]);

-- name: UpsertPermission :one
INSERT INTO permissions (id, name, description, category)
VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category
RETURNING id, name, description, category;

-- name: CreateRole :one
INSERT INTO roles (name, slug, department_name, description, status, is_system, color, icon_name, institution_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, name, slug, department_name, description, status, is_system, color, icon_name, created_at, updated_at, institution_id;

-- Role management: inactive roles too
-- name: ListRolesByInstitutionAllStatuses :many
SELECT id, name, slug, department_name, description, status, is_system, color, icon_name, created_at, updated_at, institution_id
FROM roles
WHERE institution_id = $1
ORDER BY is_system DESC, id ASC;

-- name: GetRoleForUpdate :one
SELECT id, name, slug, department_name, description, status, is_system, color, icon_name, created_at, updated_at, institution_id
FROM roles
WHERE id = $1 AND institution_id = $2
FOR UPDATE;

-- name: UpdateRole :one
UPDATE roles SET
    name = sqlc.arg(name),
    slug = sqlc.arg(slug),
    department_name = sqlc.arg(department_name),
    description = sqlc.arg(description),
    status = sqlc.arg(status),
    color = sqlc.arg(color),
    icon_name = sqlc.arg(icon_name),
    updated_at = NOW()
WHERE id = sqlc.arg(id) AND institution_id = sqlc.arg(institution_id)
RETURNING id, name, slug, department_name, description, status, is_system, color, icon_name, created_at, updated_at, institution_id;

-- System roles are never deleted
-- name: DeleteRole :execrows
DELETE FROM roles WHERE id = $1 AND institution_id = $2 AND is_system = FALSE;

-- name: AddRolePermissions :exec
INSERT INTO role_permissions (role_id, permission_id)
SELECT sqlc.arg(role_id)::INT, unnest(sqlc.arg(permission_ids)::TEXT[])
ON CONFLICT DO NOTHING;

-- name: DeleteRolePermissions :exec
DELETE FROM role_permissions WHERE role_id = $1;

-- name: ListRolePermissionsByInstitution :many
SELECT rp.role_id, rp.permission_id
FROM role_permissions rp
JOIN roles r ON rp.role_id = r.id
WHERE r.institution_id = $1
ORDER BY rp.role_id, rp.permission_id;

-- name: ListInstitutionsWithoutRoles :many
SELECT i.id FROM institutions i
WHERE NOT EXISTS (SELECT 1 FROM roles r WHERE r.institution_id = i.id)
ORDER BY i.id ASC;

-- A role with its grants: what every authenticated request is authorized by
-- (cached per role) and what assigning the role would hand out
-- name: GetRoleWithPermissionsByID :one
SELECT r.id, r.institution_id, r.slug, r.status,
       COALESCE(array_agg(rp.permission_id ORDER BY rp.permission_id)
                FILTER (WHERE rp.permission_id IS NOT NULL), '{}')::TEXT[] AS permissions
FROM roles r
LEFT JOIN role_permissions rp ON rp.role_id = r.id
WHERE r.id = sqlc.arg(id) AND r.institution_id = sqlc.arg(institution_id)
GROUP BY r.id;

-- name: GetRoleWithPermissionsBySlug :one
SELECT r.id, r.institution_id, r.slug, r.status,
       COALESCE(array_agg(rp.permission_id ORDER BY rp.permission_id)
                FILTER (WHERE rp.permission_id IS NOT NULL), '{}')::TEXT[] AS permissions
FROM roles r
LEFT JOIN role_permissions rp ON rp.role_id = r.id
WHERE r.institution_id = sqlc.arg(institution_id) AND r.slug = sqlc.arg(slug)
GROUP BY r.id;

-- The active accounts that can still manage roles (system.roles through an
-- active role). An institution is never left with none.
-- name: CountActiveRoleAdmins :one
SELECT COUNT(*)::BIGINT
FROM users u
JOIN roles r ON r.id = u.role_id AND r.institution_id = u.institution_id
JOIN role_permissions rp ON rp.role_id = r.id AND rp.permission_id = 'system.roles'
WHERE u.institution_id = sqlc.arg(institution_id)::INT AND u.status = 'active' AND r.status = 'active';

-- Serializes changes to who can manage roles in one institution (role edits,
-- role changes of accounts) until the transaction ends, so two at once cannot
-- each leave the other's last administrator standing and together leave none
-- name: LockInstitutionAccessControl :exec
SELECT pg_advisory_xact_lock(21, sqlc.arg(institution_id)::INT);
