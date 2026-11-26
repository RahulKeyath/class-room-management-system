package role

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

var (
	// ErrNotFound is returned when a role or department is missing or belongs to another institution.
	ErrNotFound = errors.New("not found")
	// ErrRoleInUse is returned when deleting a role that users are still assigned to.
	ErrRoleInUse = errors.New("role is assigned to users")
	// ErrSystemRole is returned when a change would delete, rename the key of or deactivate a system role.
	ErrSystemRole = errors.New("system roles cannot be deleted, deactivated or given a new key")
	// ErrSlugTaken is returned when the institution already has a role with the slug.
	ErrSlugTaken = errors.New("a role with this key already exists")
	// ErrDepartmentTaken is returned when the institution already has a department with the name.
	ErrDepartmentTaken = errors.New("a department with this name already exists")
	// ErrUnknownPermission is returned when a role is granted a permission that does not exist.
	ErrUnknownPermission = errors.New("unknown permission")
)

// Service encapsulates the business logic for roles, departments and the
// permission catalog. Every role and department method is scoped to the
// institution it is given, which handlers take from the authenticated token
// and never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewService creates a new role service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// inTx runs fn in a transaction, committing when it succeeds.
func (s *Service) inTx(ctx context.Context, fn func(q *db.Queries, tx pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(s.q.WithTx(tx), tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}
	return nil
}

/* ── Departments ─────────────────────────────────────────── */

// ListDepartments returns the institution's departments.
func (s *Service) ListDepartments(ctx context.Context, institutionID int32) ([]Department, error) {
	rows, err := s.q.ListDepartments(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch departments: %w", err)
	}
	departments := make([]Department, 0, len(rows))
	for _, r := range rows {
		departments = append(departments, Department{ID: r.ID, Name: r.Name})
	}
	return departments, nil
}

// CreateDepartment adds a department to the institution.
func (s *Service) CreateDepartment(ctx context.Context, institutionID int32, name string) (*Department, error) {
	row, err := s.q.CreateDepartment(ctx, db.CreateDepartmentParams{InstitutionID: institutionID, Name: name})
	if isUniqueViolation(err) {
		return nil, ErrDepartmentTaken
	}
	if err != nil {
		return nil, fmt.Errorf("failed to create department: %w", err)
	}
	return &Department{ID: row.ID, Name: row.Name}, nil
}

// RenameDepartment renames one of the institution's departments in place.
// Its roles follow by cascade, and its staff accounts' department labels are
// updated with it.
func (s *Service) RenameDepartment(ctx context.Context, institutionID int32, oldName, newName string) (*Department, error) {
	var renamed Department
	err := s.inTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		row, err := q.RenameDepartment(ctx, db.RenameDepartmentParams{
			InstitutionID: institutionID,
			OldName:       oldName,
			NewName:       newName,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if isUniqueViolation(err) {
			return ErrDepartmentTaken
		}
		if err != nil {
			return fmt.Errorf("failed to rename department: %w", err)
		}
		if err := q.RenameStaffAccountDepartment(ctx, db.RenameStaffAccountDepartmentParams{
			InstitutionID: institutionID,
			DepartmentID:  pgtype.Int4{Int32: row.ID, Valid: true},
			NewName:       newName,
		}); err != nil {
			return fmt.Errorf("failed to update staff department labels: %w", err)
		}
		renamed = Department{ID: row.ID, Name: row.Name}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &renamed, nil
}

// DeleteDepartment removes one of the institution's departments. Its roles
// move to reassignTo when one is named (it must exist), and are otherwise left
// without a department, as are its staff and courses.
func (s *Service) DeleteDepartment(ctx context.Context, institutionID int32, name, reassignTo string) error {
	return s.inTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		if reassignTo != "" {
			departments, err := q.ListDepartments(ctx, institutionID)
			if err != nil {
				return fmt.Errorf("failed to fetch departments: %w", err)
			}
			if !slices.ContainsFunc(departments, func(d db.ListDepartmentsRow) bool { return d.Name == reassignTo }) {
				return fmt.Errorf("%w: department %q", ErrNotFound, reassignTo)
			}
			if _, err := q.ReassignRolesDepartment(ctx, db.ReassignRolesDepartmentParams{
				InstitutionID: institutionID,
				OldName:       pgtype.Text{String: name, Valid: true},
				NewName:       pgtype.Text{String: reassignTo, Valid: true},
			}); err != nil {
				return fmt.Errorf("failed to reassign roles: %w", err)
			}
		}
		n, err := q.DeleteDepartment(ctx, db.DeleteDepartmentParams{InstitutionID: institutionID, Name: name})
		if err != nil {
			return fmt.Errorf("failed to delete department: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

/* ── Permissions ─────────────────────────────────────────── */

// ListPermissions retrieves all permissions ordered by category and id.
func (s *Service) ListPermissions(ctx context.Context) ([]Permission, error) {
	rows, err := s.q.ListPermissions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch permissions: %w", err)
	}
	permissions := make([]Permission, 0, len(rows))
	for _, r := range rows {
		permissions = append(permissions, Permission{
			ID:          r.ID,
			Name:        r.Name,
			Description: r.Description.String,
			Category:    r.Category,
		})
	}
	return permissions, nil
}

// SeedPermissions ensures all default permissions exist in the database. The
// catalog is platform-wide, so it is only ever seeded at startup.
func (s *Service) SeedPermissions(ctx context.Context) error {
	for _, p := range DefaultPermissions {
		_, err := s.q.UpsertPermission(ctx, db.UpsertPermissionParams{
			ID:          p.ID,
			Name:        p.Name,
			Description: pgtype.Text{String: p.Description, Valid: p.Description != ""},
			Category:    p.Category,
		})
		if err != nil {
			return fmt.Errorf("failed to seed permission %s: %w", p.ID, err)
		}
	}
	return nil
}

// checkPermissions returns ErrUnknownPermission naming the first ID that is
// not in the catalog. ids must be free of duplicates.
func checkPermissions(ctx context.Context, q *db.Queries, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	known, err := q.ListPermissionIDs(ctx, ids)
	if err != nil {
		return fmt.Errorf("failed to check permissions: %w", err)
	}
	if len(known) == len(ids) {
		return nil
	}
	for _, id := range ids {
		if !slices.Contains(known, id) {
			return fmt.Errorf("%w: %s", ErrUnknownPermission, id)
		}
	}
	return nil
}

/* ── Roles ───────────────────────────────────────────────── */

// ListPublicRoles returns the institution's active roles as the sign-in
// screen shows them, without their permissions.
func (s *Service) ListPublicRoles(ctx context.Context, institutionID int32) ([]PublicRole, error) {
	rows, err := s.q.ListRolesByInstitution(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to list roles for institution %d: %w", institutionID, err)
	}
	roles := make([]PublicRole, 0, len(rows))
	for _, r := range rows {
		roles = append(roles, PublicRole{
			ID:             r.ID,
			Name:           r.Name,
			Slug:           r.Slug,
			DepartmentName: r.DepartmentName.String,
			Description:    r.Description.String,
			Color:          r.Color,
			IconName:       r.IconName,
			InstitutionID:  r.InstitutionID,
		})
	}
	return roles, nil
}

// ListRoles returns every role of the institution, active and inactive, with
// its permissions.
func (s *Service) ListRoles(ctx context.Context, institutionID int32) ([]RoleDetail, error) {
	rows, err := s.q.ListRolesByInstitutionAllStatuses(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to list roles for institution %d: %w", institutionID, err)
	}
	grants, err := s.q.ListRolePermissionsByInstitution(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to list role permissions: %w", err)
	}
	byRole := make(map[int32][]string, len(rows))
	for _, g := range grants {
		byRole[g.RoleID] = append(byRole[g.RoleID], g.PermissionID)
	}
	roles := make([]RoleDetail, 0, len(rows))
	for _, r := range rows {
		roles = append(roles, dbRoleToDetail(r, byRole[r.ID]))
	}
	return roles, nil
}

// CreateRole creates a role in the institution with its permissions.
func (s *Service) CreateRole(ctx context.Context, institutionID int32, req RoleRequest) (*RoleDetail, error) {
	var created db.Role
	err := s.inTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		if err := checkPermissions(ctx, q, req.Permissions); err != nil {
			return err
		}
		department, err := ensureDepartment(ctx, q, institutionID, req.Department)
		if err != nil {
			return err
		}
		created, err = q.CreateRole(ctx, db.CreateRoleParams{
			Name:           req.Name,
			Slug:           req.Slug,
			DepartmentName: department,
			Description:    pgtype.Text{String: req.Description, Valid: true},
			Status:         req.Status,
			IsSystem:       false,
			Color:          req.Color,
			IconName:       req.IconName,
			InstitutionID:  institutionID,
		})
		if isUniqueViolation(err) {
			return ErrSlugTaken
		}
		if err != nil {
			return fmt.Errorf("failed to create role: %w", err)
		}
		return grant(ctx, q, created.ID, req.Permissions)
	})
	if err != nil {
		return nil, err
	}
	result := dbRoleToDetail(created, req.Permissions)
	return &result, nil
}

// UpdateRole updates one of the institution's roles and replaces its
// permissions. A system role keeps its key and stays active.
func (s *Service) UpdateRole(ctx context.Context, institutionID, id int32, req RoleRequest) (*RoleDetail, error) {
	var updated db.Role
	err := s.inTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		existing, err := q.GetRoleForUpdate(ctx, db.GetRoleForUpdateParams{ID: id, InstitutionID: institutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load role: %w", err)
		}
		if req.Slug == "" {
			req.Slug = existing.Slug
		}
		if existing.IsSystem && (req.Slug != existing.Slug || req.Status != "active") {
			return ErrSystemRole
		}
		if err := checkPermissions(ctx, q, req.Permissions); err != nil {
			return err
		}
		department, err := ensureDepartment(ctx, q, institutionID, req.Department)
		if err != nil {
			return err
		}
		updated, err = q.UpdateRole(ctx, db.UpdateRoleParams{
			ID:             id,
			InstitutionID:  institutionID,
			Name:           req.Name,
			Slug:           req.Slug,
			DepartmentName: department,
			Description:    pgtype.Text{String: req.Description, Valid: true},
			Status:         req.Status,
			Color:          req.Color,
			IconName:       req.IconName,
		})
		if isUniqueViolation(err) {
			return ErrSlugTaken
		}
		if err != nil {
			return fmt.Errorf("failed to update role: %w", err)
		}
		if err := q.DeleteRolePermissions(ctx, id); err != nil {
			return fmt.Errorf("failed to clear old permissions: %w", err)
		}
		return grant(ctx, q, id, req.Permissions)
	})
	if err != nil {
		return nil, err
	}
	result := dbRoleToDetail(updated, req.Permissions)
	return &result, nil
}

// DeleteRole removes one of the institution's roles (its permission grants
// cascade). System roles, and roles users still hold, stay.
func (s *Service) DeleteRole(ctx context.Context, institutionID, id int32) error {
	return s.inTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		existing, err := q.GetRoleForUpdate(ctx, db.GetRoleForUpdateParams{ID: id, InstitutionID: institutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load role: %w", err)
		}
		if existing.IsSystem {
			return ErrSystemRole
		}
		n, err := q.DeleteRole(ctx, db.DeleteRoleParams{ID: id, InstitutionID: institutionID})
		if isForeignKeyViolation(err) {
			return ErrRoleInUse
		}
		if err != nil {
			return fmt.Errorf("failed to delete role: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// SeedRoles gives every institution that has no roles yet the canonical default roles.
func (s *Service) SeedRoles(ctx context.Context) error {
	institutionIDs, err := s.q.ListInstitutionsWithoutRoles(ctx)
	if err != nil {
		return fmt.Errorf("failed to list institutions without roles: %w", err)
	}
	for _, institutionID := range institutionIDs {
		if err := s.inTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
			return s.SeedInstitutionRoles(ctx, tx, institutionID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// SeedInstitutionRoles creates the canonical default roles, and their
// departments, for one institution within tx.
func (s *Service) SeedInstitutionRoles(ctx context.Context, tx pgx.Tx, institutionID int32) error {
	q := s.q.WithTx(tx)
	for _, dr := range DefaultInitialRoles {
		department, err := ensureDepartment(ctx, q, institutionID, dr.Department)
		if err != nil {
			return err
		}
		created, err := q.CreateRole(ctx, db.CreateRoleParams{
			Name:           dr.Name,
			Slug:           dr.Slug,
			DepartmentName: department,
			Description:    pgtype.Text{String: dr.Description, Valid: dr.Description != ""},
			Status:         dr.Status,
			IsSystem:       dr.IsSystem,
			Color:          dr.Color,
			IconName:       dr.IconName,
			InstitutionID:  institutionID,
		})
		if err != nil {
			return fmt.Errorf("failed to seed role %s for institution %d: %w", dr.Name, institutionID, err)
		}
		if err := grant(ctx, q, created.ID, dr.Permissions); err != nil {
			return err
		}
	}
	return nil
}

// ensureDepartment creates the institution's department when it is missing,
// so a role may name a new one. An empty name is no department.
func ensureDepartment(ctx context.Context, q *db.Queries, institutionID int32, name string) (pgtype.Text, error) {
	if name == "" {
		return pgtype.Text{}, nil
	}
	if err := q.EnsureDepartment(ctx, db.EnsureDepartmentParams{InstitutionID: institutionID, Name: name}); err != nil {
		return pgtype.Text{}, fmt.Errorf("failed to ensure department %s: %w", name, err)
	}
	return pgtype.Text{String: name, Valid: true}, nil
}

func grant(ctx context.Context, q *db.Queries, roleID int32, permissionIDs []string) error {
	if len(permissionIDs) == 0 {
		return nil
	}
	if err := q.AddRolePermissions(ctx, db.AddRolePermissionsParams{RoleID: roleID, PermissionIds: permissionIDs}); err != nil {
		return fmt.Errorf("failed to grant permissions to role %d: %w", roleID, err)
	}
	return nil
}

// dbRoleToDetail converts a sqlc db.Role + permission IDs into a RoleDetail.
func dbRoleToDetail(r db.Role, permIDs []string) RoleDetail {
	createdAt := ""
	if r.CreatedAt.Valid {
		createdAt = r.CreatedAt.Time.Format(time.DateOnly)
	}
	updatedAt := ""
	if r.UpdatedAt.Valid {
		updatedAt = r.UpdatedAt.Time.Format(time.DateOnly)
	}
	if permIDs == nil {
		permIDs = []string{}
	}
	return RoleDetail{
		ID:             r.ID,
		Name:           r.Name,
		Slug:           r.Slug,
		DepartmentName: r.DepartmentName.String,
		Description:    r.Description.String,
		Status:         r.Status,
		IsSystem:       r.IsSystem,
		Color:          r.Color,
		IconName:       r.IconName,
		Permissions:    permIDs,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
		InstitutionID:  r.InstitutionID,
	}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
