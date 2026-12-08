package student

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/account"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/dbx"
)

const dateLayout = "2006-01-02"

const (
	roleStudent = "student"
	roleParent  = "parent"
)

var (
	// ErrNotFound is returned when a student is missing or belongs to another institution.
	ErrNotFound = errors.New("not found")
	// ErrInvalidReference is returned when a referenced record is not part of the caller's institution.
	ErrInvalidReference = errors.New("invalid reference")
	// ErrAdmissionTaken is returned when the admission number is already used in the institution.
	ErrAdmissionTaken = errors.New("admission number is already in use")
	// ErrAlreadyEnrolled is returned when the student account already has a student profile.
	ErrAlreadyEnrolled = errors.New("this student account is already enrolled")
	// ErrEmailInUse is returned when an email belongs to an account that cannot take the requested role.
	ErrEmailInUse = errors.New("email is already used by another account")
	// ErrSectionFull is returned when a section has no seats left.
	ErrSectionFull = errors.New("section is at capacity")
	// ErrSectionClosed is returned when a section or its term is archived.
	ErrSectionClosed = errors.New("section is archived")
)

// Service encapsulates the business logic for students and guardians. Every
// method is scoped to the institution it is given, which handlers take from the
// authenticated token and never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	// Set on a copy bound to a transaction (InTx), whose reads run in turn
	serial bool
	// Told of a student account whose tokens a change of enrolment revoked
	onSessionsRevoked func(userID int64)
}

// SetOnSessionsRevoked registers fn to be told, once committed, when a
// student account's login moves (deactivated on leaving, restored on
// returning) so its cached session is cleared immediately.
func (s *Service) SetOnSessionsRevoked(fn func(userID int64)) {
	s.onSessionsRevoked = fn
}

// studentUserStatus maps enrollment_status to the backing login status.
// Only actively enrolled students retain an active portal login; graduated,
// transferred, and inactive students are deactivated.
func studentUserStatus(enrollmentStatus string) string {
	if enrollmentStatus == "active" {
		return account.Active
	}
	return account.Inactive
}

// leftInstitution reports whether an enrolment status means the student has left.
func leftInstitution(enrollmentStatus string) bool {
	return enrollmentStatus == "inactive" || enrollmentStatus == "transferred" || enrollmentStatus == "graduated"
}

func nullableInt4(v pgtype.Int4) any {
	if !v.Valid {
		return nil
	}
	return v.Int32
}

func nullableInt8(v pgtype.Int8) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

// syncLogin moves a student's login to follow their enrolment within q's
// transaction, reporting whether it moved either way. Only an update
// (reactivate) restores a login.
func syncLogin(ctx context.Context, q *db.Queries, institutionID int32, userID int64, enrollmentStatus string, reactivate bool) (bool, error) {
	change, err := account.Plan(ctx, q, institutionID, userID, studentUserStatus(enrollmentStatus), reactivate)
	if errors.Is(err, account.ErrNotFound) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	// A learner account administers nothing, but an institution may grant its
	// role anything: Apply still refuses to sign out its last role manager
	if err := account.Apply(ctx, q, institutionID, change, false); err != nil {
		if errors.Is(err, account.ErrNotFound) {
			return false, ErrNotFound
		}
		return false, err
	}
	return change.Changes, nil
}

// NewService creates a new student service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// InTx returns a copy of s whose reads run on tx, one query after another, so
// a caller can gather several services' figures in a single transaction. It
// holds no pool, so it is for reads only.
func (s *Service) InTx(tx pgx.Tx) *Service {
	return &Service{q: s.q.WithTx(tx), serial: true}
}

// SeedDemoStudents links each institution's demo student and parent accounts to
// student and guardian profiles. Existing profiles and links are left untouched.
func (s *Service) SeedDemoStudents(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	if err := q.SeedDemoStudentProfiles(ctx, demoStudent); err != nil {
		return fmt.Errorf("failed to seed demo students: %w", err)
	}
	if err := q.SeedDemoEnrolments(ctx, demoStudent.LocalPart); err != nil {
		return fmt.Errorf("failed to seed demo enrolments: %w", err)
	}
	if err := q.SeedDemoGuardianProfiles(ctx, demoGuardian); err != nil {
		return fmt.Errorf("failed to seed demo guardians: %w", err)
	}
	if err := q.SeedDemoGuardianLinks(ctx, db.SeedDemoGuardianLinksParams{
		StudentLocalPart:  demoStudent.LocalPart,
		GuardianLocalPart: demoGuardian.LocalPart,
	}); err != nil {
		return fmt.Errorf("failed to seed demo guardian links: %w", err)
	}
	return tx.Commit(ctx)
}

// ListFilter narrows the student directory; nil fields are not applied.
type ListFilter struct {
	GradeID   *int32
	SectionID *int64
	Status    *string
	Search    *string // already escaped for ILIKE
	Page      int32
	Limit     int32
}

// ListStudents retrieves one page of the institution's students, newest first.
func (s *Service) ListStudents(ctx context.Context, institutionID int32, f ListFilter) (*StudentListResponse, error) {
	count := db.CountStudentsParams{InstitutionID: institutionID}
	if f.GradeID != nil {
		count.GradeID = pgtype.Int4{Int32: *f.GradeID, Valid: true}
	}
	if f.SectionID != nil {
		count.SectionID = pgtype.Int8{Int64: *f.SectionID, Valid: true}
	}
	if f.Status != nil {
		count.Status = pgtype.Text{String: *f.Status, Valid: true}
	}
	if f.Search != nil {
		count.Search = pgtype.Text{String: *f.Search, Valid: true}
	}

	// The total and the page are independent reads, fetched side by side
	var (
		total int64
		rows  []db.ListStudentsRow
	)
	g, gctx := dbx.NewGroup(ctx, s.serial)
	g.Go(func() (err error) {
		if total, err = s.q.CountStudents(gctx, count); err != nil {
			return fmt.Errorf("failed to count students: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if rows, err = s.q.ListStudents(gctx, db.ListStudentsParams{
			InstitutionID: count.InstitutionID,
			GradeID:       count.GradeID,
			SectionID:     count.SectionID,
			Status:        count.Status,
			Search:        count.Search,
			PageLimit:     f.Limit,
			PageOffset:    (f.Page - 1) * f.Limit,
		}); err != nil {
			return fmt.Errorf("failed to list students: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}

	items := make([]StudentListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, toListItem(row))
	}
	return &StudentListResponse{Items: items, Total: total, Page: f.Page, Limit: f.Limit}, nil
}

// Stats summarizes the institution's students by status and active students by grade.
func (s *Service) Stats(ctx context.Context, institutionID int32) (*StudentStatsResponse, error) {
	var (
		byStatus []db.CountStudentsByStatusRow
		byGrade  []db.CountActiveStudentsByGradeRow
	)
	g, gctx := dbx.NewGroup(ctx, s.serial)
	g.Go(func() (err error) {
		if byStatus, err = s.q.CountStudentsByStatus(gctx, institutionID); err != nil {
			return fmt.Errorf("failed to count students by status: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if byGrade, err = s.q.CountActiveStudentsByGrade(gctx, institutionID); err != nil {
			return fmt.Errorf("failed to count students by grade: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}

	stats := &StudentStatsResponse{ByGrade: make([]GradeCount, 0, len(byGrade))}
	for _, row := range byStatus {
		stats.Total += row.StudentCount
		switch row.EnrollmentStatus {
		case "active":
			stats.Active = row.StudentCount
		case "inactive":
			stats.Inactive = row.StudentCount
		case "graduated":
			stats.Graduated = row.StudentCount
		case "transferred":
			stats.Transferred = row.StudentCount
		}
	}
	placed := int64(0)
	for _, row := range byGrade {
		placed += row.StudentCount
		stats.ByGrade = append(stats.ByGrade, GradeCount{
			GradeID:    row.GradeID,
			GradeName:  row.GradeName,
			GradeCode:  row.GradeCode,
			LevelOrder: row.LevelOrder,
			Count:      row.StudentCount,
		})
	}
	stats.Unplaced = stats.Active - placed
	return stats, nil
}

// GetProfile retrieves a student's full profile with their guardians.
func (s *Service) GetProfile(ctx context.Context, institutionID int32, studentID int64) (*StudentProfileResponse, error) {
	row, err := s.q.GetStudentByID(ctx, db.GetStudentByIDParams{ID: studentID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch student: %w", err)
	}
	guardians, err := s.q.GetStudentGuardians(ctx, studentID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch guardians: %w", err)
	}

	profile := toProfile(row)
	profile.Guardians = make([]GuardianInfo, 0, len(guardians))
	for _, g := range guardians {
		profile.Guardians = append(profile.Guardians, toGuardianInfo(g))
	}
	return &profile, nil
}

// EnrollStudent creates or links the student account, creates the student
// profile, enrols them into their section and links the primary guardian, all
// in one transaction.
func (s *Service) EnrollStudent(ctx context.Context, institutionID int32, req EnrollStudentRequest, dob, enrolledAt pgtype.Date) (*StudentProfileResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	gradeID, sectionID, err := resolvePlacement(ctx, q, institutionID, req.GradeID, req.SectionID, pgtype.Int8{})
	if err != nil {
		return nil, err
	}
	userID, err := resolveAccount(ctx, q, institutionID, roleStudent, req.Email, req.FullName, "Student")
	if err != nil {
		return nil, err
	}

	created, err := q.CreateStudentProfile(ctx, db.CreateStudentProfileParams{
		InstitutionID:    institutionID,
		UserID:           userID,
		AdmissionNumber:  req.AdmissionNumber,
		RollNumber:       text(req.RollNumber),
		GradeID:          gradeID,
		SectionID:        sectionID,
		DateOfBirth:      dob,
		Gender:           req.Gender,
		BloodGroup:       text(req.BloodGroup),
		EmergencyContact: req.EmergencyContact,
		Address:          text(req.Address),
		EnrollmentStatus: req.EnrollmentStatus,
		EnrolledAt:       enrolledAt,
	})
	if err != nil {
		return nil, mapWriteError("failed to create student", err)
	}

	if sectionID.Valid {
		if err := q.EnrollInClass(ctx, db.EnrollInClassParams{ClassID: sectionID.Int64, StudentID: userID}); err != nil {
			return nil, fmt.Errorf("failed to enrol student in section: %w", err)
		}
	}
	if req.Guardian != nil {
		guardianID, err := resolveGuardian(ctx, q, institutionID, *req.Guardian)
		if err != nil {
			return nil, err
		}
		if err := linkGuardian(ctx, q, created.ID, guardianID, true, true); err != nil {
			return nil, err
		}
	}
	// Recording a student who has already left keeps them from signing in; it
	// never reactivates a linked account
	loginChanged, err := syncLogin(ctx, q, institutionID, userID, req.EnrollmentStatus, false)
	if err != nil {
		return nil, err
	}
	severity := audit.SeverityInfo
	if leftInstitution(req.EnrollmentStatus) {
		severity = audit.SeverityWarning
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryStudents,
		Action:        "student.enrolled",
		Severity:      severity,
		ResourceType:  "student",
		ResourceID:    audit.ID(created.ID),
		ResourceLabel: req.FullName,
		Summary:       fmt.Sprintf("Enrolled %s (admission %s)", req.FullName, req.AdmissionNumber),
		Metadata: map[string]any{
			"user_id":           userID,
			"admission_number":  req.AdmissionNumber,
			"grade_id":          nullableInt4(gradeID),
			"section_id":        nullableInt8(sectionID),
			"enrollment_status": req.EnrollmentStatus,
			"guardian_linked":   req.Guardian != nil,
			"login_disabled":    loginChanged,
		},
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit enrolment", err)
	}
	if loginChanged && s.onSessionsRevoked != nil {
		s.onSessionsRevoked(userID)
	}
	return s.GetProfile(ctx, institutionID, created.ID)
}

// UpdateStudent replaces a student's details. Moving the student to another
// section moves their enrolment with them.
func (s *Service) UpdateStudent(ctx context.Context, institutionID int32, studentID int64, req UpdateStudentRequest, dob pgtype.Date) (*StudentProfileResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	existing, err := q.GetStudentForUpdate(ctx, db.GetStudentForUpdateParams{ID: studentID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch student: %w", err)
	}

	gradeID, sectionID, err := resolvePlacement(ctx, q, institutionID, req.GradeID, req.SectionID, existing.SectionID)
	if err != nil {
		return nil, err
	}
	accountBefore, err := q.GetUserByID(ctx, existing.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch student account: %w", err)
	}
	if _, err := q.UpdateStudentProfile(ctx, db.UpdateStudentProfileParams{
		ID:               studentID,
		InstitutionID:    institutionID,
		AdmissionNumber:  req.AdmissionNumber,
		RollNumber:       text(req.RollNumber),
		GradeID:          gradeID,
		SectionID:        sectionID,
		DateOfBirth:      dob,
		Gender:           req.Gender,
		BloodGroup:       text(req.BloodGroup),
		EmergencyContact: req.EmergencyContact,
		Address:          text(req.Address),
		EnrollmentStatus: req.EnrollmentStatus,
	}); err != nil {
		return nil, mapWriteError("failed to update student", err)
	}
	if err := q.UpdateUserFullName(ctx, db.UpdateUserFullNameParams{ID: existing.UserID, FullName: req.FullName}); err != nil {
		return nil, fmt.Errorf("failed to update student name: %w", err)
	}
	// Only an actively enrolled student signs in; leaving (or returning) moves the login with them
	loginChanged, err := syncLogin(ctx, q, institutionID, existing.UserID, req.EnrollmentStatus, true)
	if err != nil {
		return nil, err
	}

	if existing.SectionID != sectionID {
		if existing.SectionID.Valid {
			if err := q.RemoveClassEnrolment(ctx, db.RemoveClassEnrolmentParams{ClassID: existing.SectionID.Int64, StudentID: existing.UserID}); err != nil {
				return nil, fmt.Errorf("failed to remove previous enrolment: %w", err)
			}
		}
		if sectionID.Valid {
			if err := q.EnrollInClass(ctx, db.EnrollInClassParams{ClassID: sectionID.Int64, StudentID: existing.UserID}); err != nil {
				return nil, fmt.Errorf("failed to enrol student in section: %w", err)
			}
		}
	}

	login := accountBefore.Status
	if loginChanged {
		login = studentUserStatus(req.EnrollmentStatus)
	}
	changes := audit.Changes{}.
		Set("full_name", accountBefore.FullName, req.FullName).
		Set("admission_number", existing.AdmissionNumber, req.AdmissionNumber).
		Set("roll_number", existing.RollNumber.String, req.RollNumber).
		Set("grade_id", nullableInt4(existing.GradeID), nullableInt4(gradeID)).
		Set("section_id", nullableInt8(existing.SectionID), nullableInt8(sectionID)).
		Set("enrollment_status", existing.EnrollmentStatus, req.EnrollmentStatus).
		Set("login_status", accountBefore.Status, login)
	if existing.EmergencyContact != req.EmergencyContact || existing.Address.String != req.Address ||
		existing.DateOfBirth != dob || existing.Gender != req.Gender || existing.BloodGroup.String != req.BloodGroup {
		changes["personal_details"] = map[string]any{"changed": true}
	}
	leaving := existing.EnrollmentStatus != req.EnrollmentStatus && leftInstitution(req.EnrollmentStatus)
	severity := audit.SeverityInfo
	if leaving || loginChanged {
		severity = audit.SeverityWarning
	}
	summary := fmt.Sprintf("Updated student %s", req.FullName)
	switch {
	case existing.EnrollmentStatus != req.EnrollmentStatus:
		summary += fmt.Sprintf(": %s → %s", existing.EnrollmentStatus, req.EnrollmentStatus)
	case existing.SectionID != sectionID:
		summary += ": moved to another section"
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryStudents,
		Action:        "student.updated",
		Severity:      severity,
		ResourceType:  "student",
		ResourceID:    audit.ID(studentID),
		ResourceLabel: req.FullName,
		Summary:       summary,
		Changes:       changes,
		Metadata:      map[string]any{"user_id": existing.UserID, "sessions_revoked": loginChanged && login != "active"},
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit student update", err)
	}
	if loginChanged && s.onSessionsRevoked != nil {
		// The account's login moved (and its tokens, leaving, were revoked) in
		// the transaction; its cached session goes now
		s.onSessionsRevoked(existing.UserID)
	}
	return s.GetProfile(ctx, institutionID, studentID)
}

// LinkGuardian links an existing or new guardian to a student. A guardian made
// primary takes over from the student's previous primary guardian.
func (s *Service) LinkGuardian(ctx context.Context, institutionID int32, studentID int64, req LinkGuardianRequest) (*StudentProfileResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	student, err := q.GetStudentForUpdate(ctx, db.GetStudentForUpdateParams{ID: studentID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, fmt.Errorf("failed to fetch student: %w", err)
	}

	var guardianID int64
	if req.GuardianID != nil {
		guardian, err := q.GetGuardian(ctx, db.GetGuardianParams{ID: *req.GuardianID, InstitutionID: institutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: guardian_id is not part of this institution", ErrInvalidReference)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to fetch guardian: %w", err)
		}
		guardianID = guardian.ID
	} else {
		guardianID, err = resolveGuardian(ctx, q, institutionID, *req.Guardian)
		if err != nil {
			return nil, err
		}
	}

	canPickup := req.CanPickup == nil || *req.CanPickup
	if err := linkGuardian(ctx, q, studentID, guardianID, req.IsPrimary, canPickup); err != nil {
		return nil, err
	}
	studentAccount, err := q.GetUserByID(ctx, student.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch student account: %w", err)
	}
	metadata := map[string]any{
		"guardian_id":  guardianID,
		"is_primary":   req.IsPrimary,
		"can_pickup":   canPickup,
		"new_guardian": req.GuardianID == nil,
	}
	if req.Guardian != nil {
		metadata["relationship"] = req.Guardian.Relationship
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryStudents,
		Action:        "student.guardian.linked",
		ResourceType:  "student",
		ResourceID:    audit.ID(studentID),
		ResourceLabel: studentAccount.FullName,
		Summary:       fmt.Sprintf("Linked guardian #%d to %s", guardianID, studentAccount.FullName),
		Metadata:      metadata,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit guardian link", err)
	}
	return s.GetProfile(ctx, institutionID, studentID)
}

// resolvePlacement checks the grade and section against the institution and
// returns the placement to store. A section implies its grade. Only a section the
// student is joining is checked for being open and having a free seat, so a
// student already in a section can still be edited after it fills up.
func resolvePlacement(ctx context.Context, q *db.Queries, institutionID int32, gradeID *int32, sectionID *int64, current pgtype.Int8) (pgtype.Int4, pgtype.Int8, error) {
	var grade pgtype.Int4
	if gradeID != nil {
		if _, err := q.GetGrade(ctx, db.GetGradeParams{InstitutionID: institutionID, ID: *gradeID}); errors.Is(err, pgx.ErrNoRows) {
			return grade, pgtype.Int8{}, fmt.Errorf("%w: grade_id is not part of this institution", ErrInvalidReference)
		} else if err != nil {
			return grade, pgtype.Int8{}, fmt.Errorf("failed to fetch grade: %w", err)
		}
		grade = pgtype.Int4{Int32: *gradeID, Valid: true}
	}
	if sectionID == nil {
		return grade, pgtype.Int8{}, nil
	}

	section, err := q.GetSectionPlacement(ctx, db.GetSectionPlacementParams{InstitutionID: pgtype.Int4{Int32: institutionID, Valid: true}, ID: *sectionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return grade, pgtype.Int8{}, fmt.Errorf("%w: section_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return grade, pgtype.Int8{}, fmt.Errorf("failed to fetch section: %w", err)
	}
	if grade.Valid && section.GradeID != grade {
		return grade, pgtype.Int8{}, fmt.Errorf("%w: section_id does not belong to grade_id", ErrInvalidReference)
	}

	joining := !current.Valid || current.Int64 != section.ID
	if joining {
		if section.Status != "active" || section.TermStatus == "archived" {
			return grade, pgtype.Int8{}, ErrSectionClosed
		}
		if section.EnrolledCount >= int64(section.Capacity) {
			return grade, pgtype.Int8{}, ErrSectionFull
		}
	}
	return section.GradeID, pgtype.Int8{Int64: section.ID, Valid: true}, nil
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

// resolveGuardian returns the guardian profile for the email, creating the parent
// account and profile as needed. An existing profile is reused as-is so siblings
// share one guardian.
func resolveGuardian(ctx context.Context, q *db.Queries, institutionID int32, in GuardianInput) (int64, error) {
	userID, err := resolveAccount(ctx, q, institutionID, roleParent, in.Email, in.FullName, "Guardian")
	if errors.Is(err, ErrEmailInUse) {
		return 0, fmt.Errorf("guardian %w", err)
	}
	if err != nil {
		return 0, err
	}
	existing, err := q.GetGuardianByUserID(ctx, userID)
	if err == nil {
		return existing.ID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("failed to fetch guardian: %w", err)
	}

	created, err := q.CreateGuardianProfile(ctx, db.CreateGuardianProfileParams{
		InstitutionID:  institutionID,
		UserID:         userID,
		Relationship:   in.Relationship,
		Occupation:     text(in.Occupation),
		Phone:          in.Phone,
		AlternatePhone: text(in.AlternatePhone),
		Address:        text(in.Address),
	})
	if err != nil {
		return 0, mapWriteError("failed to create guardian", err)
	}
	return created.ID, nil
}

func linkGuardian(ctx context.Context, q *db.Queries, studentID, guardianID int64, isPrimary, canPickup bool) error {
	if isPrimary {
		if err := q.ClearPrimaryGuardian(ctx, db.ClearPrimaryGuardianParams{StudentID: studentID, GuardianID: guardianID}); err != nil {
			return fmt.Errorf("failed to clear primary guardian: %w", err)
		}
	}
	if _, err := q.LinkStudentGuardian(ctx, db.LinkStudentGuardianParams{
		StudentID:  studentID,
		GuardianID: guardianID,
		IsPrimary:  isPrimary,
		CanPickup:  canPickup,
	}); err != nil {
		return mapWriteError("failed to link guardian", err)
	}
	return nil
}

// mapWriteError turns unique violations into domain errors by the constraint hit.
func mapWriteError(msg string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "uq_students_institution_admission":
			return ErrAdmissionTaken
		case "students_user_id_key":
			return ErrAlreadyEnrolled
		case "uq_users_institution_email", "uq_users_institution_lower_email", "users_email_key":
			return ErrEmailInUse
		}
	}
	return fmt.Errorf("%s: %w", msg, err)
}

func text(v string) pgtype.Text {
	return pgtype.Text{String: v, Valid: true}
}

func optionalText(v pgtype.Text) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func optionalDate(v pgtype.Date) *string {
	if !v.Valid {
		return nil
	}
	d := v.Time.Format(dateLayout)
	return &d
}

func toListItem(row db.ListStudentsRow) StudentListItem {
	item := StudentListItem{
		ID:               row.ID,
		UserID:           row.UserID,
		FullName:         row.StudentName,
		Email:            row.StudentEmail,
		AdmissionNumber:  row.AdmissionNumber,
		RollNumber:       row.RollNumber.String,
		GradeName:        optionalText(row.GradeName),
		GradeCode:        optionalText(row.GradeCode),
		SectionName:      optionalText(row.SectionName),
		ClassName:        optionalText(row.ClassName),
		DateOfBirth:      optionalDate(row.DateOfBirth),
		Gender:           row.Gender,
		EnrollmentStatus: row.EnrollmentStatus,
		EnrolledAt:       row.EnrolledAt.Time.Format(dateLayout),
	}
	if row.GradeID.Valid {
		item.GradeID = &row.GradeID.Int32
	}
	if row.SectionID.Valid {
		item.SectionID = &row.SectionID.Int64
	}
	if row.GuardianID.Valid {
		item.PrimaryGuardian = &GuardianSummary{
			ID:           row.GuardianID.Int64,
			FullName:     row.GuardianName.String,
			Email:        row.GuardianEmail.String,
			Phone:        row.GuardianPhone.String,
			Relationship: row.GuardianRelationship.String,
		}
	}
	return item
}

func toProfile(row db.GetStudentByIDRow) StudentProfileResponse {
	profile := StudentProfileResponse{
		ID:                row.ID,
		UserID:            row.UserID,
		FullName:          row.StudentName,
		Email:             row.StudentEmail,
		AdmissionNumber:   row.AdmissionNumber,
		RollNumber:        row.RollNumber.String,
		GradeName:         optionalText(row.GradeName),
		GradeCode:         optionalText(row.GradeCode),
		SectionName:       optionalText(row.SectionName),
		ClassName:         optionalText(row.ClassName),
		RoomNumber:        optionalText(row.RoomNumber),
		TermName:          optionalText(row.TermName),
		ClassTeacherName:  optionalText(row.ClassTeacherName),
		ClassTeacherEmail: optionalText(row.ClassTeacherEmail),
		DateOfBirth:       optionalDate(row.DateOfBirth),
		Gender:            row.Gender,
		BloodGroup:        row.BloodGroup.String,
		EmergencyContact:  row.EmergencyContact,
		Address:           row.Address.String,
		EnrollmentStatus:  row.EnrollmentStatus,
		EnrolledAt:        row.EnrolledAt.Time.Format(dateLayout),
		CreatedAt:         row.CreatedAt.Time.UTC().Format(time.RFC3339),
	}
	if row.GradeID.Valid {
		profile.GradeID = &row.GradeID.Int32
	}
	if row.SectionID.Valid {
		profile.SectionID = &row.SectionID.Int64
	}
	return profile
}

func toGuardianInfo(row db.GetStudentGuardiansRow) GuardianInfo {
	return GuardianInfo{
		ID:             row.GuardianID,
		UserID:         row.UserID,
		FullName:       row.GuardianName,
		Email:          row.GuardianEmail,
		Relationship:   row.Relationship,
		Phone:          row.Phone,
		AlternatePhone: row.AlternatePhone.String,
		Occupation:     row.Occupation.String,
		IsPrimary:      row.IsPrimary,
		CanPickup:      row.CanPickup,
	}
}
