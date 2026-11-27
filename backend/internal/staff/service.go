package staff

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/dbx"
)

const dateLayout = "2006-01-02"

const (
	roleTeacher = "teacher"
	roleStaff   = "staff"
)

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

// CreateStaff creates or links the staff member's account and attaches their
// staff profile in one transaction.
func (s *Service) CreateStaff(ctx context.Context, institutionID int32, req CreateStaffRequest, joiningDate pgtype.Date) (*StaffProfileResponse, error) {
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

	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit staff onboarding", err)
	}
	return s.GetProfile(ctx, institutionID, created.ID)
}

// UpdateStaff replaces a staff member's details and keeps their account's name,
// title and department in step. An invalid joining date keeps the current one.
func (s *Service) UpdateStaff(ctx context.Context, institutionID int32, staffID int64, req UpdateStaffRequest, joiningDate pgtype.Date) (*StaffProfileResponse, error) {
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

	departmentID, departmentName, err := resolveDepartment(ctx, q, institutionID, req.DepartmentID)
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

	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit staff update", err)
	}
	return s.GetProfile(ctx, institutionID, staffID)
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
	n, err := s.q.DeleteCourseAssignment(ctx, db.DeleteCourseAssignmentParams{ID: assignmentID, InstitutionID: institutionID})
	if err != nil {
		return fmt.Errorf("failed to delete course assignment: %w", err)
	}
	if n == 0 {
		return ErrAssignmentNotFound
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
	departmentID, departmentName, err := resolveDepartment(ctx, s.q, institutionID, req.DepartmentID)
	if err != nil {
		return nil, err
	}
	created, err := s.q.CreateCourse(ctx, db.CreateCourseParams{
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
// with the role when it does not exist. An account that exists elsewhere or with
// another role is never taken over.
func resolveAccount(ctx context.Context, q *db.Queries, institutionID int32, role, email, fullName, title string) (int64, error) {
	existing, err := q.GetUserByEmail(ctx, email)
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
		case "users_email_key":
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
