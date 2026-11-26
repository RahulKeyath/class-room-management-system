-- name: GetUserByEmail :one
SELECT id, institution_id, role_id, role, email, password_hash, full_name, title, department, status, token_version, created_at
FROM users
WHERE email = $1 LIMIT 1;

-- Signing in happens before the account's institution is known, so it goes
-- through auth_lookup_user_by_email, the one lookup allowed past row-level security
-- name: GetLoginUserByEmail :one
SELECT id, institution_id, role_id, role, email, password_hash, full_name, title, department, status, token_version
FROM auth_lookup_user_by_email(sqlc.arg(email)::TEXT);

-- name: GetUserByID :one
SELECT id, institution_id, role_id, role, email, password_hash, full_name, title, department, status, token_version, created_at
FROM users
WHERE id = $1 LIMIT 1;

-- What every authenticated request is checked against
-- name: GetUserSession :one
SELECT institution_id, role, status, token_version
FROM users
WHERE id = $1;

-- Invalidates every token issued to the account so far
-- name: BumpUserTokenVersion :exec
UPDATE users SET token_version = token_version + 1
WHERE id = $1;

-- Demo seeding only: an existing account is overwritten
-- name: CreateUser :one
INSERT INTO users (
    institution_id, role_id, email, password_hash, full_name, title, department, status, role
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
ON CONFLICT (email) DO UPDATE SET
    password_hash = EXCLUDED.password_hash,
    role_id = EXCLUDED.role_id,
    role = EXCLUDED.role,
    full_name = EXCLUDED.full_name,
    title = EXCLUDED.title,
    department = EXCLUDED.department,
    status = EXCLUDED.status
RETURNING id, institution_id, role_id, role, email, full_name, title, department, status, created_at;

-- A registering institution's first administrator. Never an upsert: an email
-- that is already taken fails, rather than handing its account over.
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
