-- Signing in names the institution, so the lookup never leaves it. It goes
-- through auth_lookup_user_by_institution_email, the one lookup allowed past
-- row-level security.
-- name: GetLoginUserByInstitutionAndEmail :one
SELECT id, institution_id, role_id, role, email, password_hash, full_name, title, department, status, token_version
FROM auth_lookup_user_by_institution_email(
    sqlc.arg(institution_id)::INT,
    sqlc.arg(email)::TEXT
);

-- An email is unique within an institution only, so every lookup by email names one
-- name: GetUserByInstitutionAndEmail :one
SELECT id, institution_id, role_id, role, email, password_hash, full_name, title, department, status, token_version, created_at
FROM users
WHERE institution_id = sqlc.arg(institution_id)::INT AND LOWER(email) = LOWER(sqlc.arg(email)::TEXT)
LIMIT 1;

-- name: GetUserByID :one
SELECT id, institution_id, role_id, role, email, password_hash, full_name, title, department, status, token_version, created_at
FROM users
WHERE id = $1 LIMIT 1;

-- What every authenticated request is checked against: the account, and
-- whether the role it holds is still active in its institution
-- name: GetUserSession :one
SELECT u.institution_id, u.role_id, u.role, u.status, u.token_version,
       COALESCE(r.status, 'inactive')::TEXT AS role_status
FROM users u
LEFT JOIN roles r ON r.id = u.role_id AND r.institution_id = u.institution_id
WHERE u.id = $1;

-- A role's key is mirrored onto its accounts (users.role), which tokens carry
-- name: SyncUserRoleSlugByRoleID :exec
UPDATE users SET role = sqlc.arg(slug)::TEXT
WHERE role_id = sqlc.arg(role_id)::INT AND institution_id = sqlc.arg(institution_id)::INT
  AND role <> sqlc.arg(slug)::TEXT;

-- Moves an account to another role, revoking every token issued to it
-- name: UpdateUserRole :execrows
UPDATE users SET
    role_id = sqlc.arg(role_id)::INT,
    role = sqlc.arg(slug)::TEXT,
    token_version = token_version + 1
WHERE id = sqlc.arg(id) AND institution_id = sqlc.arg(institution_id)::INT;

-- Invalidates every token issued to the account so far
-- name: BumpUserTokenVersion :exec
UPDATE users SET token_version = token_version + 1
WHERE id = $1;

-- Synchronizes account login status with profile lifecycle state and, when
-- deactivating, revokes every token issued to the account.
-- name: SetUserStatus :execrows
UPDATE users SET
    status = sqlc.arg(status)::VARCHAR,
    token_version = CASE
        WHEN sqlc.arg(revoke)::BOOLEAN THEN token_version + 1
        ELSE token_version
    END
WHERE id = sqlc.arg(id) AND institution_id = sqlc.arg(institution_id)::INT;

-- Demo seeding only: an existing account is overwritten
-- name: CreateUser :one
INSERT INTO users (
    institution_id, role_id, email, password_hash, full_name, title, department, status, role
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
ON CONFLICT (institution_id, email) DO UPDATE SET
    password_hash = EXCLUDED.password_hash,
    role_id = EXCLUDED.role_id,
    role = EXCLUDED.role,
    full_name = EXCLUDED.full_name,
    title = EXCLUDED.title,
    department = EXCLUDED.department,
    status = EXCLUDED.status
RETURNING id, institution_id, role_id, role, email, full_name, title, department, status, created_at;

-- A registering institution's first administrator. Never an upsert: an email
-- already taken in the institution fails, rather than handing its account over.
-- name: CreateInstitutionAdmin :one
INSERT INTO users (
    institution_id, role_id, email, password_hash, full_name, title, department, status, role
) VALUES (
    $1, $2, $3, $4, $5, 'Institution Administrator', 'Administration', 'active', 'admin'
)
RETURNING id;

-- name: ListUsersByInstitution :many
SELECT id, institution_id, role_id, role, email, full_name, title, department, status, created_at
FROM users
WHERE institution_id = $1
ORDER BY id;

-- Demo accounts are only ever seeded on the demo institutions' domains
-- name: ListDemoInstitutionDomains :many
SELECT id, domain FROM institutions
WHERE domain = ANY(sqlc.arg(domains)::TEXT[])
ORDER BY id ASC;

-- name: GetRoleIDByInstitutionAndSlug :one
SELECT id FROM roles WHERE institution_id = $1 AND slug = $2;

-- name: GetInstitutionBrief :one
SELECT id, name, short_name FROM institutions WHERE id = $1;
