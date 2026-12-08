package staff

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/account"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/dbx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

const dateLayout = "2006-01-02"

const (
	// The default role of a new staff member
	roleTeacher = "teacher"
	// The demo registrar's role
	roleStaff = "staff"
	// The administrator role, guarded like any role that grants system.roles
	roleAdmin = "admin"
)

// learnerRoles are the roles students and guardians are enrolled with; staff
// are never given them.
var learnerRoles = []string{"student", "parent"}

var (
	// ErrNotFound is returned when a staff member is missing or belongs to another institution.
	ErrNotFound = errors.New("not found")
	// ErrAssignmentNotFound is returned when a course assignment is missing or belongs to another institution.
	ErrAssignmentNotFound = errors.New("course assignment not found")
	// ErrInvalidReference is returned when a referenced record is not part of the caller's institution.
	ErrInvalidReference = errors.New("invalid reference")
	// ErrEmployeeIDTaken is returned when the employee ID is already used in the institution.
	ErrEmployeeIDTaken = errors.New("employee ID is already in use")
	// ErrAlreadyOnboarded is returned when the account already has a staff profile.
	ErrAlreadyOnboarded = errors.New("this account already has a staff profile")
	// ErrPrivilegedRole is returned when a staff member would be given (or
	// moved off, or signed out of) a role administering access that the actor
	// may not hand out.
	ErrPrivilegedRole = errors.New("you may not assign, remove or deactivate a role with system privileges")
	// ErrLastRoleAdmin is returned when a change (of role, or a departure)
	// would leave the institution without an active account that can manage roles.
	ErrLastRoleAdmin = account.ErrLastRoleAdmin
	// ErrEmailInUse is returned when an email belongs to an account that cannot take the requested role.
	ErrEmailInUse = errors.New("email is already used by another account")
	// ErrCourseCodeTaken is returned when the course code is already used in the institution.
	ErrCourseCodeTaken = errors.New("course code is already in use")
	// ErrAlreadyAssigned is returned when the section already has the subject for the term.
	ErrAlreadyAssigned = errors.New("this subject is already assigned for the section this term")
	// ErrSectionClosed is returned when a section or its term is archived.
	ErrSectionClosed = errors.New("section is archived")
	// ErrCourseArchived is returned when an archived course is assigned.
	ErrCourseArchived = errors.New("course is archived")
	// ErrStaffInactive is returned when a resigned or retired staff member is given a subject.
	ErrStaffInactive = errors.New("staff member has left the institution")
)

// Service encapsulates the business logic for staff, the course catalog and
// course assignments. Every method is scoped to the institution it is given,
// which handlers take from the authenticated token and never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	// Set on a copy bound to a transaction (InTx), whose reads run in turn
	serial bool
	// Told of an account whose tokens a role change revoked
	onSessionsRevoked func(userID int64)
}

// SetOnSessionsRevoked registers fn to be told, once committed, of every
// account a role change has signed out (its token version bumped), so cached
// sessions can be dropped at once.
func (s *Service) SetOnSessionsRevoked(fn func(userID int64)) {
	s.onSessionsRevoked = fn
}

// NewService creates a new staff service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// InTx returns a copy of s whose reads run on tx, one query after another, so
// a caller can gather several services' figures in a single transaction. It
// holds no pool, so it is for reads only.
func (s *Service) InTx(tx pgx.Tx) *Service {
	return &Service{q: s.q.WithTx(tx), serial: true}
}

// SeedDemoStaff seeds the default course catalog into institutions without one,
// links the demo teacher and staff accounts to staff profiles and gives the demo
// teacher sample course assignments. Existing records are left untouched.
func (s *Service) SeedDemoStaff(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	institutionIDs, err := q.ListInstitutionsWithoutCourses(ctx)
	if err != nil {
		return fmt.Errorf("failed to list institutions without courses: %w", err)
	}
	for _, institutionID := range institutionIDs {
		// Each institution has its own departments; the catalog joins its Academics one
		var departmentID pgtype.Int4
		if id, err := q.GetDepartmentIDByName(ctx, db.GetDepartmentIDByNameParams{
			InstitutionID: institutionID,
			Name:          defaultCourseDepartment,
		}); err == nil {
			departmentID = pgtype.Int4{Int32: id, Valid: true}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("failed to look up course department: %w", err)
		}
		for _, c := range defaultCourses {
			if _, err := q.CreateCourse(ctx, db.CreateCourseParams{
				InstitutionID: institutionID,
				Name:          c.Name,
				Code:          c.Code,
				DepartmentID:  departmentID,
				Description:   text(c.Description),
				Credits:       numeric(c.Credits),
				Status:        "active",
			}); err != nil {
				return fmt.Errorf("failed to seed course %s: %w", c.Code, err)
			}
		}
	}

	for _, profile := range demoStaff {
		if err := q.SeedDemoStaffProfiles(ctx, profile); err != nil {
			return fmt.Errorf("failed to seed demo staff %s: %w", profile.LocalPart, err)
		}
	}
	if err := q.SeedDemoCourseAssignments(ctx, demoAssignments); err != nil {
		return fmt.Errorf("failed to seed demo course assignments: %w", err)
	}
	return tx.Commit(ctx)
}

// ListFilter narrows the staff directory; nil fields are not applied.
type ListFilter struct {
	DepartmentID   *int32
	Status         *string
	EmploymentType *string
	Search         *string // already escaped for ILIKE
	Page           int32
	Limit          int32
}

// ListStaff retrieves one page of the institution's staff, newest first.
func (s *Service) ListStaff(ctx context.Context, institutionID int32, f ListFilter) (*StaffListResponse, error) {
	count := db.CountStaffProfilesParams{InstitutionID: institutionID}
	if f.DepartmentID != nil {
		count.DepartmentID = pgtype.Int4{Int32: *f.DepartmentID, Valid: true}
	}
	if f.Status != nil {
		count.Status = pgtype.Text{String: *f.Status, Valid: true}
	}
	if f.EmploymentType != nil {
		count.EmploymentType = pgtype.Text{String: *f.EmploymentType, Valid: true}
	}
	if f.Search != nil {
		count.Search = pgtype.Text{String: *f.Search, Valid: true}
	}

	// The total and the page are independent reads, fetched side by side
	var (
		total int64
		rows  []db.ListStaffProfilesRow
	)
	g, gctx := dbx.NewGroup(ctx, s.serial)
	g.Go(func() (err error) {
		if total, err = s.q.CountStaffProfiles(gctx, count); err != nil {
			return fmt.Errorf("failed to count staff: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if rows, err = s.q.ListStaffProfiles(gctx, db.ListStaffProfilesParams{
			InstitutionID:  count.InstitutionID,
			DepartmentID:   count.DepartmentID,
			Status:         count.Status,
			EmploymentType: count.EmploymentType,
			Search:         count.Search,
			PageLimit:      f.Limit,
			PageOffset:     (f.Page - 1) * f.Limit,
		}); err != nil {
			return fmt.Errorf("failed to list staff: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}

	items := make([]StaffListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, toListItem(row))
	}
	return &StaffListResponse{Items: items, Total: total, Page: f.Page, Limit: f.Limit}, nil
}

// Stats summarizes the institution's staff by status and the current term's subject coverage.
func (s *Service) Stats(ctx context.Context, institutionID int32) (*StaffStatsResponse, error) {
	var (
		byStatus  []db.CountStaffByStatusRow
		workforce db.GetStaffWorkforceRow
		coverage  db.GetCourseCoverageRow
	)
	g, gctx := dbx.NewGroup(ctx, s.serial)
	g.Go(func() (err error) {
		if byStatus, err = s.q.CountStaffByStatus(gctx, institutionID); err != nil {
			return fmt.Errorf("failed to count staff by status: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if workforce, err = s.q.GetStaffWorkforce(gctx, institutionID); err != nil {
			return fmt.Errorf("failed to summarize workforce: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if coverage, err = s.q.GetCourseCoverage(gctx, institutionID); err != nil {
			return fmt.Errorf("failed to summarize course coverage: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}

	stats := &StaffStatsResponse{
		ActiveTeachers:    workforce.ActiveTeachers,
		Departments:       workforce.Departments,
		ActiveSections:    coverage.ActiveSections,
		CoveredSections:   coverage.CoveredSections,
		ActiveAssignments: coverage.ActiveAssignments,
	}
	for _, row := range byStatus {
		stats.Total += row.StaffCount
		switch row.Status {
		case "active":
			stats.Active = row.StaffCount
		case "on_leave":
			stats.OnLeave = row.StaffCount
		case "resigned":
			stats.Resigned = row.StaffCount
		case "retired":
			stats.Retired = row.StaffCount
		}
	}
	return stats, nil
}

// GetProfile retrieves a staff member's full profile with their homerooms and subjects.
func (s *Service) GetProfile(ctx context.Context, institutionID int32, staffID int64) (*StaffProfileResponse, error) {
	row, err := s.q.GetStaffProfileByID(ctx, db.GetStaffProfileByIDParams{ID: staffID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch staff member: %w", err)
	}
	homerooms, err := s.q.ListTeacherHomerooms(ctx, db.ListTeacherHomeroomsParams{
		InstitutionID: pgtype.Int4{Int32: institutionID, Valid: true},
		TeacherID:     pgtype.Int8{Int64: row.UserID, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to fetch homerooms: %w", err)
	}
	courses, err := s.listAssignments(ctx, institutionID, row.UserID)
	if err != nil {
		return nil, err
	}

	profile := toProfile(row)
	profile.Courses = courses
	profile.Homerooms = make([]HomeroomItem, 0, len(homerooms))
	for _, h := range homerooms {
		profile.Homerooms = append(profile.Homerooms, HomeroomItem{
			SectionID:     h.ID,
			ClassName:     h.ClassName,
			SectionName:   h.SectionName,
			RoomNumber:    h.RoomNumber,
			GradeName:     h.GradeName,
			GradeCode:     h.GradeCode,
			TermID:        h.TermID,
			TermName:      h.TermName,
			IsCurrentTerm: h.IsCurrent,
			EnrolledCount: h.EnrolledCount,
		})
	}
	return &profile, nil
}

// CreateStaff creates or links the staff member's account, with the role
// asked for (which the actor must be allowed to hand out), and attaches their
// staff profile in one transaction.
func (s *Service) CreateStaff(ctx context.Context, actor Actor, req CreateStaffRequest, joiningDate pgtype.Date) (*StaffProfileResponse, error) {
	institutionID := actor.InstitutionID
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	role, err := assignableRole(ctx, q, actor, req.Role)
	if err != nil {
		return nil, err
	}
	departmentID, departmentName, err := resolveDepartment(ctx, q, institutionID, req.DepartmentID)
	if err != nil {
		return nil, err
	}
	userID, err := resolveAccount(ctx, q, institutionID, req.Role, req.Email, req.FullName, req.Designation)
	if err != nil {
		return nil, err
	}

	created, err := q.CreateStaffProfile(ctx, db.CreateStaffProfileParams{
		InstitutionID:    institutionID,
		UserID:           userID,
		EmployeeID:       req.EmployeeID,
		Designation:      req.Designation,
		Qualification:    text(req.Qualification),
		Specialization:   text(req.Specialization),
		DepartmentID:     departmentID,
		JoiningDate:      joiningDate,
		EmploymentType:   req.EmploymentType,
		Phone:            req.Phone,
		EmergencyContact: req.EmergencyContact,
		Address:          text(req.Address),
		Status:           req.Status,
	})
	if err != nil {
		return nil, mapWriteError("failed to create staff profile", err)
	}
	if err := q.UpdateStaffAccount(ctx, db.UpdateStaffAccountParams{
		ID:         userID,
		FullName:   req.FullName,
		Title:      req.Designation,
		Department: departmentName,
	}); err != nil {
		return nil, fmt.Errorf("failed to update staff account: %w", err)
	}
	// Onboarding someone who has already left (to keep their record) leaves
	// them unable to sign in; it never reactivates a linked account
	loginChanged, err := syncLogin(ctx, q, actor, userID, req.Status, false, false)
	if err != nil {
		return nil, err
	}
	severity := audit.SeverityInfo
	if privileged(role.Permissions) || loginChanged {
		severity = audit.SeverityWarning
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryStaff,
		Action:        "staff.created",
		Severity:      severity,
		ResourceType:  "staff",
		ResourceID:    audit.ID(created.ID),
		ResourceLabel: req.FullName,
		Summary:       fmt.Sprintf("Onboarded %s as %s (%s)", req.FullName, req.Designation, role.Slug),
		Metadata: map[string]any{
			"user_id":         userID,
			"employee_id":     req.EmployeeID,
			"email":           req.Email,
			"role":            role.Slug,
			"department":      departmentName,
			"status":          req.Status,
			"employment_type": req.EmploymentType,
			"login_disabled":  loginChanged,
		},
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit staff onboarding", err)
	}
	if loginChanged && s.onSessionsRevoked != nil {
		s.onSessionsRevoked(userID)
	}
	return s.GetProfile(ctx, institutionID, created.ID)
}

// UpdateStaff replaces a staff member's details and keeps their account's name,
// title and department in step. An invalid joining date keeps the current one.
// A role in the request moves the account to it, when the actor may hand out
// both that role and the one the account holds now, and revokes the account's
// tokens. The account's login follows the staff status: a resigned or retired
// member cannot sign in (their tokens stop working at once), and one made
// active or on leave again can. No change may leave the institution without
// an active account that can manage roles.
func (s *Service) UpdateStaff(ctx context.Context, actor Actor, staffID int64, req UpdateStaffRequest, joiningDate pgtype.Date) (*StaffProfileResponse, error) {
	institutionID := actor.InstitutionID
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	existing, err := q.GetStaffForUpdate(ctx, db.GetStaffForUpdateParams{ID: staffID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch staff member: %w", err)
	}
	if !joiningDate.Valid {
		joiningDate = existing.JoiningDate
	}
	accountBefore, err := q.GetUserByID(ctx, existing.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch staff account: %w", err)
	}

	departmentID, departmentName, err := resolveDepartment(ctx, q, institutionID, req.DepartmentID)
	if err != nil {
		return nil, err
	}
	roleChanged, err := changeRole(ctx, q, actor, existing.UserID, req.Role)
	if err != nil {
		return nil, err
	}
	if _, err := q.UpdateStaffProfile(ctx, db.UpdateStaffProfileParams{
		ID:               staffID,
		InstitutionID:    institutionID,
		EmployeeID:       req.EmployeeID,
		Designation:      req.Designation,
		Qualification:    text(req.Qualification),
		Specialization:   text(req.Specialization),
		DepartmentID:     departmentID,
		JoiningDate:      joiningDate,
		EmploymentType:   req.EmploymentType,
		Phone:            req.Phone,
		EmergencyContact: req.EmergencyContact,
		Address:          text(req.Address),
		Status:           req.Status,
	}); err != nil {
		return nil, mapWriteError("failed to update staff profile", err)
	}
	if err := q.UpdateStaffAccount(ctx, db.UpdateStaffAccountParams{
		ID:         existing.UserID,
		FullName:   req.FullName,
		Title:      req.Designation,
		Department: departmentName,
	}); err != nil {
		return nil, fmt.Errorf("failed to update staff account: %w", err)
	}
	// After the role change, so a departure is checked against the role the
	// account holds now (and its tokens are revoked once, not twice)
	loginChanged, err := syncLogin(ctx, q, actor, existing.UserID, req.Status, true, roleChanged)
	if err != nil {
		return nil, err
	}
	if err := logStaffUpdate(ctx, q, institutionID, existing, accountBefore, req, departmentName, roleChanged, loginChanged); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit staff update", err)
	}
	if (roleChanged || loginChanged) && s.onSessionsRevoked != nil {
		// The account's role, tokens or login status changed in the
		// transaction; its cached session goes now
		s.onSessionsRevoked(existing.UserID)
	}
	return s.GetProfile(ctx, institutionID, staffID)
}

// logStaffUpdate records what an update moved. A change of role, a departure
// or a login switched on or off is a warning; contact details are noted as
// changed without their values.
func logStaffUpdate(ctx context.Context, q *db.Queries, institutionID int32, before db.StaffProfile, account db.GetUserByIDRow,
	req UpdateStaffRequest, departmentName string, roleChanged, loginChanged bool) error {
	role := account.Role
	if roleChanged {
		role = req.Role
	}
	login := account.Status
	if loginChanged {
		login = staffUserStatus(req.Status)
	}
	changes := audit.Changes{}.
		Set("full_name", account.FullName, req.FullName).
		Set("employee_id", before.EmployeeID, req.EmployeeID).
		Set("designation", before.Designation, req.Designation).
		Set("department", account.Department, departmentName).
		Set("employment_type", before.EmploymentType, req.EmploymentType).
		Set("status", before.Status, req.Status).
		Set("role", account.Role, role).
		Set("login_status", account.Status, login)
	if before.Phone != req.Phone || before.EmergencyContact != req.EmergencyContact || before.Address.String != req.Address {
		changes["contact_details"] = map[string]any{"changed": true}
	}

	severity := audit.SeverityInfo
	leaving := before.Status != req.Status && (req.Status == "resigned" || req.Status == "retired")
	if roleChanged || loginChanged || leaving {
		severity = audit.SeverityWarning
	}
	summary := fmt.Sprintf("Updated staff member %s", req.FullName)
	switch {
	case roleChanged:
		summary += fmt.Sprintf(": role %s → %s", account.Role, role)
	case leaving:
		summary += fmt.Sprintf(": %s", req.Status)
	}
	return audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryStaff,
		Action:        "staff.updated",
		Severity:      severity,
		ResourceType:  "staff",
		ResourceID:    audit.ID(before.ID),
		ResourceLabel: req.FullName,
		Summary:       summary,
		Changes:       changes,
		Metadata:      map[string]any{"user_id": before.UserID, "sessions_revoked": roleChanged || loginChanged},
	})
}

// privileged reports whether grants include a system permission.
func privileged(perms []string) bool {
	for _, p := range perms {
		if strings.HasPrefix(p, "system.") {
			return true
		}
	}
	return false
}

// staffUserStatus maps a staff profile status to the backing login status.
// Resigned and retired staff have left the institution and cannot sign in;
// staff on leave keep their login, as they keep their teaching (see
// ErrStaffInactive).
func staffUserStatus(profileStatus string) string {
	if profileStatus == "resigned" || profileStatus == "retired" {
		return account.Inactive
	}
	return account.Active
}

// syncLogin moves the staff member's login to follow their profile status
// within q's transaction, reporting whether it moved either way. Only an update
// (reactivate) restores a login. Changing the login of an account holding a
// role that administers access is as guarded as changing that role
// (ErrPrivilegedRole), and deactivating may not leave the institution without
// anyone who can manage roles (ErrLastRoleAdmin).
func syncLogin(ctx context.Context, q *db.Queries, actor Actor, userID int64, profileStatus string, reactivate, tokensRevoked bool) (bool, error) {
	change, err := account.Plan(ctx, q, actor.InstitutionID, userID, staffUserStatus(profileStatus), reactivate)
	if errors.Is(err, account.ErrNotFound) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if !change.Changes {
		return false, nil
	}
	if acct := change.Account; acct.RoleID.Valid {
		current, err := q.GetRoleWithPermissionsByID(ctx, db.GetRoleWithPermissionsByIDParams{ID: acct.RoleID.Int32, InstitutionID: actor.InstitutionID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, fmt.Errorf("failed to fetch current role: %w", err)
		}
		if err == nil && !mayHandOut(actor, current.Slug, current.Permissions) {
			return false, ErrPrivilegedRole
		}
	}
	if err := account.Apply(ctx, q, actor.InstitutionID, change, tokensRevoked); err != nil {
		if errors.Is(err, account.ErrNotFound) {
			return false, ErrNotFound
		}
		return false, err
	}
	return change.Changes, nil
}

// assignableRole is the institution's role with the key, when the actor may
// give it to a staff member: it must be active, not a learner role, and, when
// it administers access (or is the administrator role), one the actor's own
// grants allow handing out (rbac.MayAssign).
func assignableRole(ctx context.Context, q *db.Queries, actor Actor, slug string) (db.GetRoleWithPermissionsBySlugRow, error) {
	role, err := q.GetRoleWithPermissionsBySlug(ctx, db.GetRoleWithPermissionsBySlugParams{InstitutionID: actor.InstitutionID, Slug: slug})
	if errors.Is(err, pgx.ErrNoRows) {
		return role, fmt.Errorf("%w: role %q is not a role of your institution", ErrInvalidReference, slug)
	}
	if err != nil {
		return role, fmt.Errorf("failed to fetch role: %w", err)
	}
	if role.Status != "active" {
		return role, fmt.Errorf("%w: role %q is inactive", ErrInvalidReference, slug)
	}
	if slices.Contains(learnerRoles, role.Slug) {
		return role, fmt.Errorf("%w: students and guardians are enrolled, not onboarded as staff", ErrInvalidReference)
	}
	if !mayHandOut(actor, role.Slug, role.Permissions) {
		return role, ErrPrivilegedRole
	}
	return role, nil
}

// mayHandOut reports whether the actor may give (or take away) a role with
// the key and grants. The administrator role is guarded as system.roles is,
// whatever it has been left granting.
func mayHandOut(actor Actor, slug string, perms []string) bool {
	target := rbac.NewSet(perms...)
	if slug == roleAdmin {
		target[rbac.SystemRoles] = struct{}{}
	}
	return rbac.MayAssign(actor.Permissions, target)
}

// changeRole moves the account to the role with the key, within q's
// transaction, reporting whether it moved. An empty key, or the account's own,
// changes nothing.
func changeRole(ctx context.Context, q *db.Queries, actor Actor, userID int64, slug string) (bool, error) {
	if slug == "" {
		return false, nil
	}
	account, err := q.GetUserByID(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("failed to fetch staff account: %w", err)
	}
	if !account.InstitutionID.Valid || account.InstitutionID.Int32 != actor.InstitutionID {
		return false, ErrNotFound
	}
	if account.Role == slug {
		return false, nil
	}
	role, err := assignableRole(ctx, q, actor, slug)
	if err != nil {
		return false, err
	}
	// Taking a privileged role away is as guarded as handing it out
	if account.RoleID.Valid {
		current, err := q.GetRoleWithPermissionsByID(ctx, db.GetRoleWithPermissionsByIDParams{ID: account.RoleID.Int32, InstitutionID: actor.InstitutionID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, fmt.Errorf("failed to fetch current role: %w", err)
		}
		if err == nil && !mayHandOut(actor, current.Slug, current.Permissions) {
			return false, ErrPrivilegedRole
		}
	}

	if err := q.LockInstitutionAccessControl(ctx, actor.InstitutionID); err != nil {
		return false, fmt.Errorf("failed to lock roles: %w", err)
	}
	before, err := q.CountActiveRoleAdmins(ctx, actor.InstitutionID)
	if err != nil {
		return false, fmt.Errorf("failed to count role administrators: %w", err)
	}
	n, err := q.UpdateUserRole(ctx, db.UpdateUserRoleParams{ID: userID, InstitutionID: actor.InstitutionID, RoleID: role.ID, Slug: role.Slug})
	if err != nil {
		return false, fmt.Errorf("failed to change role: %w", err)
	}
	if n == 0 {
		return false, ErrNotFound
	}
	after, err := q.CountActiveRoleAdmins(ctx, actor.InstitutionID)
	if err != nil {
		return false, fmt.Errorf("failed to count role administrators: %w", err)
	}
	if before > 0 && after == 0 {
		return false, ErrLastRoleAdmin
	}
	return true, nil
}

// ListTeacherCourses lists every subject the staff member teaches, current term first.
func (s *Service) ListTeacherCourses(ctx context.Context, institutionID int32, staffID int64) ([]CourseAssignmentItem, error) {
	row, err := s.q.GetStaffProfileByID(ctx, db.GetStaffProfileByIDParams{ID: staffID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch staff member: %w", err)
	}
	return s.listAssignments(ctx, institutionID, row.UserID)
}

// AssignCourse assigns a subject to the staff member for a section. The course,
// section, term and staff member must all belong to the caller's institution.
func (s *Service) AssignCourse(ctx context.Context, institutionID int32, staffID int64, req AssignCourseRequest) (*CourseAssignmentItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	teacher, err := q.GetStaffForUpdate(ctx, db.GetStaffForUpdateParams{ID: staffID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch staff member: %w", err)
	}
	if teacher.Status == "resigned" || teacher.Status == "retired" {
		return nil, ErrStaffInactive
	}

	course, err := q.GetCourse(ctx, db.GetCourseParams{InstitutionID: institutionID, ID: req.CourseID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: course_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch course: %w", err)
	}
	if course.Status != "active" {
		return nil, ErrCourseArchived
	}

	section, err := q.GetSectionForAssignment(ctx, db.GetSectionForAssignmentParams{
		InstitutionID: pgtype.Int4{Int32: institutionID, Valid: true},
		ID:            req.SectionID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: section_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch section: %w", err)
	}
	if req.AcademicTermID != nil && *req.AcademicTermID != section.AcademicTermID.Int32 {
		return nil, fmt.Errorf("%w: section_id does not belong to academic_term_id", ErrInvalidReference)
	}
	if section.Status != "active" || section.TermStatus == "archived" {
		return nil, ErrSectionClosed
	}

	created, err := q.CreateCourseAssignment(ctx, db.CreateCourseAssignmentParams{
		InstitutionID:  institutionID,
		AcademicTermID: section.AcademicTermID.Int32,
		CourseID:       course.ID,
		SectionID:      section.ID,
		TeacherID:      teacher.UserID,
		PeriodsPerWeek: req.PeriodsPerWeek,
		Status:         "active",
	})
	if err != nil {
		return nil, mapWriteError("failed to assign course", err)
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryStaff,
		Action:        "staff.course.assigned",
		ResourceType:  "course_assignment",
		ResourceID:    audit.ID(created.ID),
		ResourceLabel: fmt.Sprintf("%s · section #%d", course.Code, section.ID),
		Summary:       fmt.Sprintf("Assigned %s (%s) in section #%d to staff member #%d", course.Name, course.Code, section.ID, staffID),
		Metadata: map[string]any{
			"staff_id":         staffID,
			"teacher_user_id":  teacher.UserID,
			"course_id":        course.ID,
			"course_code":      course.Code,
			"section_id":       section.ID,
			"academic_term_id": section.AcademicTermID.Int32,
			"periods_per_week": req.PeriodsPerWeek,
		},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit course assignment", err)
	}

	assignments, err := s.listAssignments(ctx, institutionID, teacher.UserID)
	if err != nil {
		return nil, err
	}
	for _, a := range assignments {
		if a.ID == created.ID {
			return &a, nil
		}
	}
	return nil, fmt.Errorf("course assignment %d missing after commit", created.ID)
}

// RemoveCourseAssignment deletes one of the institution's course assignments.
func (s *Service) RemoveCourseAssignment(ctx context.Context, institutionID int32, assignmentID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	removed, err := q.DeleteCourseAssignment(ctx, db.DeleteCourseAssignmentParams{ID: assignmentID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAssignmentNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to delete course assignment: %w", err)
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryStaff,
		Action:        "staff.course.removed",
		ResourceType:  "course_assignment",
		ResourceID:    audit.ID(removed.ID),
		ResourceLabel: fmt.Sprintf("Course assignment #%d", removed.ID),
		Summary:       fmt.Sprintf("Removed course assignment #%d", removed.ID),
		Metadata: map[string]any{
			"teacher_user_id":  removed.TeacherID,
			"course_id":        removed.CourseID,
			"section_id":       removed.SectionID,
			"academic_term_id": removed.AcademicTermID,
		},
	}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit course assignment removal: %w", err)
	}
	return nil
}

// ListCourses retrieves the institution's course catalog by name.
func (s *Service) ListCourses(ctx context.Context, institutionID int32) ([]CourseResponse, error) {
	rows, err := s.q.ListCourses(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to list courses: %w", err)
	}
	courses := make([]CourseResponse, 0, len(rows))
	for _, row := range rows {
		courses = append(courses, CourseResponse{
			ID:                row.ID,
			Name:              row.Name,
			Code:              row.Code,
			DepartmentID:      optionalInt4(row.DepartmentID),
			DepartmentName:    optionalText(row.DepartmentName),
			Description:       row.Description.String,
			Credits:           credits(row.Credits),
			Status:            row.Status,
			ActiveAssignments: row.ActiveAssignments,
			CreatedAt:         row.CreatedAt.Time.UTC().Format(time.RFC3339),
		})
	}
	return courses, nil
}

// CreateCourse adds a subject to the institution's course catalog.
func (s *Service) CreateCourse(ctx context.Context, institutionID int32, req CreateCourseRequest) (*CourseResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	departmentID, departmentName, err := resolveDepartment(ctx, q, institutionID, req.DepartmentID)
	if err != nil {
		return nil, err
	}
	created, err := q.CreateCourse(ctx, db.CreateCourseParams{
		InstitutionID: institutionID,
		Name:          req.Name,
		Code:          req.Code,
		DepartmentID:  departmentID,
		Description:   text(req.Description),
		Credits:       numeric(*req.Credits),
		Status:        req.Status,
	})
	if err != nil {
		return nil, mapWriteError("failed to create course", err)
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryAcademics,
		Action:        "course.created",
		ResourceType:  "course",
		ResourceID:    audit.ID(created.ID),
		ResourceLabel: fmt.Sprintf("%s (%s)", created.Name, created.Code),
		Summary:       fmt.Sprintf("Added %s (%s) to the course catalog", created.Name, created.Code),
		Metadata:      map[string]any{"code": created.Code, "department": departmentName, "status": created.Status},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit course", err)
	}

	course := &CourseResponse{
		ID:           created.ID,
		Name:         created.Name,
		Code:         created.Code,
		DepartmentID: optionalInt4(created.DepartmentID),
		Description:  created.Description.String,
		Credits:      credits(created.Credits),
		Status:       created.Status,
		CreatedAt:    created.CreatedAt.Time.UTC().Format(time.RFC3339),
	}
	if departmentID.Valid {
		course.DepartmentName = &departmentName
	}
	return course, nil
}

func (s *Service) listAssignments(ctx context.Context, institutionID int32, teacherID int64) ([]CourseAssignmentItem, error) {
	rows, err := s.q.ListCourseAssignmentsByTeacher(ctx, db.ListCourseAssignmentsByTeacherParams{
		InstitutionID: institutionID,
		TeacherID:     teacherID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list course assignments: %w", err)
	}
	items := make([]CourseAssignmentItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, CourseAssignmentItem{
			ID:             row.ID,
			AcademicTermID: row.AcademicTermID,
			TermName:       row.TermName,
			IsCurrentTerm:  row.TermIsCurrent,
			CourseID:       row.CourseID,
			CourseName:     row.CourseName,
			CourseCode:     row.CourseCode,
			SectionID:      row.SectionID,
			ClassName:      row.ClassName,
			SectionName:    row.SectionName,
			GradeName:      row.GradeName,
			GradeCode:      row.GradeCode,
			TeacherID:      row.TeacherID,
			PeriodsPerWeek: row.PeriodsPerWeek,
			Status:         row.Status,
		})
	}
	return items, nil
}

// resolveDepartment checks the department exists and returns it with its name,
// which is mirrored onto the account. Departments are shared by all institutions.
func resolveDepartment(ctx context.Context, q *db.Queries, institutionID int32, departmentID *int32) (pgtype.Int4, string, error) {
	if departmentID == nil {
		return pgtype.Int4{}, "", nil
	}
	department, err := q.GetDepartmentByID(ctx, db.GetDepartmentByIDParams{ID: *departmentID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return pgtype.Int4{}, "", fmt.Errorf("%w: department_id does not exist", ErrInvalidReference)
	}
	if err != nil {
		return pgtype.Int4{}, "", fmt.Errorf("failed to fetch department: %w", err)
	}
	return pgtype.Int4{Int32: department.ID, Valid: true}, department.Name, nil
}

// resolveAccount returns the institution's account for the email, creating it
// with the role when it does not exist. Emails are unique per institution, so
// an account with the same email at another institution is a separate person's
// sign-in and is left alone; one in this institution with another role is never
// taken over.
func resolveAccount(ctx context.Context, q *db.Queries, institutionID int32, role, email, fullName, title string) (int64, error) {
	existing, err := q.GetUserByInstitutionAndEmail(ctx, db.GetUserByInstitutionAndEmailParams{
		InstitutionID: institutionID,
		Email:         email,
	})
	if err == nil {
		if !existing.InstitutionID.Valid || existing.InstitutionID.Int32 != institutionID || existing.Role != role {
			return 0, ErrEmailInUse
		}
		return existing.ID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("failed to look up account: %w", err)
	}

	// Institutions may delete non-system roles; the account then has no role to sign in with
	var roleID pgtype.Int4
	if id, err := q.GetRoleIDByInstitutionAndSlug(ctx, db.GetRoleIDByInstitutionAndSlugParams{InstitutionID: institutionID, Slug: role}); err == nil {
		roleID = pgtype.Int4{Int32: id, Valid: true}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("failed to look up %s role: %w", role, err)
	}

	created, err := q.CreateMemberAccount(ctx, db.CreateMemberAccountParams{
		InstitutionID: pgtype.Int4{Int32: institutionID, Valid: true},
		RoleID:        roleID,
		Email:         email,
		FullName:      fullName,
		Title:         title,
		Role:          role,
	})
	if err != nil {
		return 0, mapWriteError("failed to create account", err)
	}
	return created.ID, nil
}

// mapWriteError turns unique violations into domain errors by the constraint hit.
func mapWriteError(msg string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "uq_staff_institution_employee_id":
			return ErrEmployeeIDTaken
		case "staff_profiles_user_id_key":
			return ErrAlreadyOnboarded
		case "uq_users_institution_email", "uq_users_institution_lower_email", "users_email_key":
			return ErrEmailInUse
		case "uq_courses_institution_code":
			return ErrCourseCodeTaken
		case "uq_term_course_section":
			return ErrAlreadyAssigned
		}
	}
	return fmt.Errorf("%s: %w", msg, err)
}

func text(v string) pgtype.Text {
	return pgtype.Text{String: v, Valid: true}
}

// numeric stores credits with the column's single decimal place.
func numeric(v float64) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(int64(math.Round(v * 10))), Exp: -1, Valid: true}
}

func credits(v pgtype.Numeric) float64 {
	f, err := v.Float64Value()
	if err != nil || !f.Valid {
		return 0
	}
	return math.Round(f.Float64*10) / 10
}

func optionalText(v pgtype.Text) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func optionalInt4(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

func toListItem(row db.ListStaffProfilesRow) StaffListItem {
	homerooms := row.HomeroomSections
	if homerooms == nil {
		homerooms = []string{}
	}
	return StaffListItem{
		ID:                   row.ID,
		UserID:               row.UserID,
		FullName:             row.FullName,
		Email:                row.Email,
		Role:                 row.Role,
		EmployeeID:           row.EmployeeID,
		Designation:          row.Designation,
		DepartmentID:         optionalInt4(row.DepartmentID),
		DepartmentName:       optionalText(row.DepartmentName),
		EmploymentType:       row.EmploymentType,
		Phone:                row.Phone,
		JoiningDate:          row.JoiningDate.Time.Format(dateLayout),
		Status:               row.Status,
		HomeroomSections:     homerooms,
		AssignedCoursesCount: row.AssignedCoursesCount,
		WeeklyPeriods:        row.WeeklyPeriods,
	}
}

func toProfile(row db.GetStaffProfileByIDRow) StaffProfileResponse {
	return StaffProfileResponse{
		ID:               row.ID,
		UserID:           row.UserID,
		FullName:         row.FullName,
		Email:            row.Email,
		Role:             row.Role,
		EmployeeID:       row.EmployeeID,
		Designation:      row.Designation,
		Qualification:    row.Qualification.String,
		Specialization:   row.Specialization.String,
		DepartmentID:     optionalInt4(row.DepartmentID),
		DepartmentName:   optionalText(row.DepartmentName),
		JoiningDate:      row.JoiningDate.Time.Format(dateLayout),
		EmploymentType:   row.EmploymentType,
		Phone:            row.Phone,
		EmergencyContact: row.EmergencyContact,
		Address:          row.Address.String,
		Status:           row.Status,
		CreatedAt:        row.CreatedAt.Time.UTC().Format(time.RFC3339),
	}
}
