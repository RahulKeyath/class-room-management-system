package institution

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// ErrNotFound is returned when no institution has the requested id.
var ErrNotFound = errors.New("institution not found")

// ErrDuplicate is returned when the code or domain is already registered.
var ErrDuplicate = errors.New("institution code or domain already registered")

// ErrAdminEmailTaken is returned when the administrator's email already has an
// account at the institution. Accounts at other institutions do not count:
// emails are unique per institution.
var ErrAdminEmailTaken = errors.New("the administrator email already has an account")

const defaultGradient = "from-blue-500 to-indigo-600"

// maxSearchResults bounds a directory search (?q=).
const maxSearchResults = 50

const selectColumns = `id, name, short_name, code, type, city, campus, domain, established, COALESCE(motto, ''), gradient`

// RoleSeeder creates the default roles of a newly registered institution.
type RoleSeeder interface {
	SeedInstitutionRoles(ctx context.Context, tx pgx.Tx, institutionID int32) error
}

// AcademicSeeder creates the default academic year and grades of a newly registered institution.
type AcademicSeeder interface {
	SeedInstitutionDefaults(ctx context.Context, tx pgx.Tx, institutionID int32) error
}

// Service encapsulates the business logic for institutions.
type Service struct {
	pool           *pgxpool.Pool
	q              *db.Queries
	roleSeeder     RoleSeeder
	academicSeeder AcademicSeeder
	// seeders give a new institution other modules' defaults (staff leave
	// types), after its roles and academic structure, in the same transaction
	seeders []DefaultsSeeder
}

// DefaultsSeeder gives a newly registered institution a module's defaults.
type DefaultsSeeder interface {
	SeedInstitutionDefaults(ctx context.Context, tx pgx.Tx, institutionID int32) error
}

// AddSeeder adds a module's defaults to every institution registered from
// now on. It is called before the service is used.
func (s *Service) AddSeeder(seeder DefaultsSeeder) { s.seeders = append(s.seeders, seeder) }

// NewService creates a new institution service.
func NewService(pool *pgxpool.Pool, roleSeeder RoleSeeder, academicSeeder AcademicSeeder) *Service {
	return &Service{pool: pool, q: db.New(pool), roleSeeder: roleSeeder, academicSeeder: academicSeeder}
}

// DemoDomains are the domains of the demo institutions, the only ones demo
// accounts (whose passwords are public) are ever seeded on.
func DemoDomains() []string {
	domains := make([]string, len(defaultInstitutions))
	for i, inst := range defaultInstitutions {
		domains[i] = inst.Domain
	}
	return domains
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanInstitution(row rowScanner) (Institution, error) {
	var i Institution
	err := row.Scan(&i.ID, &i.Name, &i.ShortName, &i.Code, &i.Type, &i.City,
		&i.Campus, &i.Domain, &i.Established, &i.Motto, &i.Gradient)
	return i, err
}

// List searches the institution directory: at most maxSearchResults matches
// by name, short name, code, city or domain, ordered by name. An empty search
// matches nothing; the directory is never listed whole.
func (s *Service) List(ctx context.Context, search string) ([]Institution, error) {
	institutions := make([]Institution, 0)
	if search == "" {
		return institutions, nil
	}
	query := `SELECT ` + selectColumns + ` FROM institutions
		WHERE name ILIKE $1 OR short_name ILIKE $1 OR code ILIKE $1 OR city ILIKE $1 OR domain ILIKE $1
		ORDER BY name ASC LIMIT $2`
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search) + "%"
	rows, err := s.pool.Query(ctx, query, pattern, maxSearchResults)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch institutions: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		i, err := scanInstitution(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan institution: %w", err)
		}
		institutions = append(institutions, i)
	}
	return institutions, rows.Err()
}

// GetByID returns one institution's directory entry.
func (s *Service) GetByID(ctx context.Context, id int32) (*Institution, error) {
	i, err := scanInstitution(s.pool.QueryRow(ctx, `SELECT `+selectColumns+` FROM institutions WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch institution: %w", err)
	}
	return &i, nil
}

func (s *Service) insert(ctx context.Context, q rowQuerier, i Institution) (*Institution, error) {
	row := q.QueryRow(ctx, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established, motto, gradient)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING `+selectColumns,
		i.Name, i.ShortName, i.Code, i.Type, i.City, i.Campus, i.Domain, i.Established, i.Motto, i.Gradient)
	created, err := scanInstitution(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrDuplicate
		}
		return nil, fmt.Errorf("failed to create institution: %w", err)
	}
	return &created, nil
}

// Register onboards an institution in one transaction: the institution, its
// default roles and departments, its default academic year and grades, and
// its first administrator, who can sign in straight away. Either all of it is
// created or none of it.
func (s *Service) Register(ctx context.Context, req CreateInstitutionRequest) (*Institution, error) {
	gradient := req.Gradient
	if gradient == "" {
		gradient = defaultGradient
	}
	// Hashed before the transaction starts, so it holds no locks while argon2 runs
	passwordHash, err := auth.HashPassword(req.AdminPassword)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	created, err := s.insert(ctx, tx, Institution{
		Name:        req.Name,
		ShortName:   req.ShortName,
		Code:        req.Code,
		Type:        req.Type,
		City:        req.City,
		Campus:      req.Campus,
		Domain:      req.Domain,
		Established: req.Established,
		Motto:       req.Motto,
		Gradient:    gradient,
	})
	if err != nil {
		return nil, err
	}
	// Everything after this belongs to the new institution
	if err := tenant.SetLocal(ctx, tx, created.ID); err != nil {
		return nil, err
	}
	if err := s.roleSeeder.SeedInstitutionRoles(ctx, tx, created.ID); err != nil {
		return nil, fmt.Errorf("failed to seed roles for institution %d: %w", created.ID, err)
	}
	if err := s.academicSeeder.SeedInstitutionDefaults(ctx, tx, created.ID); err != nil {
		return nil, fmt.Errorf("failed to seed academic structure for institution %d: %w", created.ID, err)
	}
	for _, seeder := range s.seeders {
		if err := seeder.SeedInstitutionDefaults(ctx, tx, created.ID); err != nil {
			return nil, fmt.Errorf("failed to seed defaults for institution %d: %w", created.ID, err)
		}
	}

	q := s.q.WithTx(tx)
	adminRoleID, err := q.GetRoleIDByInstitutionAndSlug(ctx, db.GetRoleIDByInstitutionAndSlugParams{
		InstitutionID: created.ID,
		Slug:          "admin",
	})
	if err != nil {
		return nil, fmt.Errorf("failed to find admin role for institution %d: %w", created.ID, err)
	}
	adminUserID, err := q.CreateInstitutionAdmin(ctx, db.CreateInstitutionAdminParams{
		InstitutionID: pgtype.Int4{Int32: created.ID, Valid: true},
		RoleID:        pgtype.Int4{Int32: adminRoleID, Valid: true},
		Email:         req.AdminEmail,
		PasswordHash:  passwordHash,
		FullName:      req.AdminName,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrAdminEmailTaken
		}
		return nil, fmt.Errorf("failed to create administrator: %w", err)
	}
	// The trail starts with the institution: registered, by its first administrator
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID:   created.ID,
		Category:        audit.CategorySystem,
		Action:          "institution.registered",
		ActorUserID:     audit.Ptr(adminUserID),
		ActorRoleID:     audit.Ptr(adminRoleID),
		ActorRoleSlug:   "admin",
		ActorIdentifier: req.AdminEmail,
		ResourceType:    "institution",
		ResourceID:      audit.ID(created.ID),
		ResourceLabel:   created.Name,
		Summary:         fmt.Sprintf("Registered %s, with %s as its first administrator", created.Name, req.AdminEmail),
		Metadata:        map[string]any{"code": created.Code, "domain": created.Domain, "type": created.Type},
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit institution: %w", err)
	}
	return created, nil
}

// SeedDefaults inserts the canonical demo institutions when the table is empty.
func (s *Service) SeedDefaults(ctx context.Context) error {
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM institutions`).Scan(&count); err != nil {
		return fmt.Errorf("failed to count institutions: %w", err)
	}
	if count > 0 {
		return nil
	}
	for _, inst := range defaultInstitutions {
		if _, err := s.insert(ctx, s.pool, inst); err != nil {
			return fmt.Errorf("failed to seed %s: %w", inst.ShortName, err)
		}
	}
	return nil
}
