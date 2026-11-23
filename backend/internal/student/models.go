package student

// StudentFields are the student details shared by enrolment and update.
type StudentFields struct {
	FullName         string `json:"full_name"`
	AdmissionNumber  string `json:"admission_number"`
	RollNumber       string `json:"roll_number"`
	GradeID          *int32 `json:"grade_id"`
	SectionID        *int64 `json:"section_id"`
	DateOfBirth      string `json:"date_of_birth"` // "YYYY-MM-DD", optional
	Gender           string `json:"gender"`
	BloodGroup       string `json:"blood_group"`
	EmergencyContact string `json:"emergency_contact"`
	Address          string `json:"address"`
	EnrollmentStatus string `json:"enrollment_status"`
}

// GuardianInput identifies a guardian by email, creating the account and
// profile when the institution does not have them yet.
type GuardianInput struct {
	FullName       string `json:"full_name"`
	Email          string `json:"email"`
	Phone          string `json:"phone"`
	AlternatePhone string `json:"alternate_phone"`
	Relationship   string `json:"relationship"`
	Occupation     string `json:"occupation"`
	Address        string `json:"address"`
}

// EnrollStudentRequest is the payload for enrolling a student. A student account
// with the email is linked if it exists in the institution, otherwise created.
type EnrollStudentRequest struct {
	StudentFields
	Email      string         `json:"email"`
	EnrolledAt string         `json:"enrolled_at"` // "YYYY-MM-DD", defaults to today
	Guardian   *GuardianInput `json:"guardian"`    // optional; becomes the primary guardian
}

// UpdateStudentRequest is the payload for updating a student; every field is
// replaced, so a missing section_id removes the student from their section.
// The email is the account's sign-in identity and is not changed here.
type UpdateStudentRequest = StudentFields

// LinkGuardianRequest is the payload for linking a guardian to a student, either an
// existing guardian of the institution by guardian_id or one described by guardian.
type LinkGuardianRequest struct {
	GuardianID *int64         `json:"guardian_id"`
	Guardian   *GuardianInput `json:"guardian"`
	IsPrimary  bool           `json:"is_primary"`
	CanPickup  *bool          `json:"can_pickup"` // defaults to true
}

// GuardianSummary is the primary guardian shown in the student directory.
type GuardianSummary struct {
	ID           int64  `json:"id"`
	FullName     string `json:"full_name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Relationship string `json:"relationship"`
}

// StudentListItem is a student as listed in the directory.
type StudentListItem struct {
	ID               int64            `json:"id"`
	UserID           int64            `json:"user_id"`
	FullName         string           `json:"full_name"`
	Email            string           `json:"email"`
	AdmissionNumber  string           `json:"admission_number"`
	RollNumber       string           `json:"roll_number"`
	GradeID          *int32           `json:"grade_id"`
	GradeName        *string          `json:"grade_name"`
	GradeCode        *string          `json:"grade_code"`
	SectionID        *int64           `json:"section_id"`
	SectionName      *string          `json:"section_name"`
	ClassName        *string          `json:"class_name"`
	DateOfBirth      *string          `json:"date_of_birth"`
	Gender           string           `json:"gender"`
	EnrollmentStatus string           `json:"enrollment_status"`
	EnrolledAt       string           `json:"enrolled_at"`
	PrimaryGuardian  *GuardianSummary `json:"primary_guardian"`
}

// StudentListResponse is one page of the student directory.
type StudentListResponse struct {
	Items []StudentListItem `json:"items"`
	Total int64             `json:"total"`
	Page  int32             `json:"page"`
	Limit int32             `json:"limit"`
}

// GuardianInfo is a guardian linked to a student.
type GuardianInfo struct {
	ID             int64  `json:"id"`
	UserID         int64  `json:"user_id"`
	FullName       string `json:"full_name"`
	Email          string `json:"email"`
	Relationship   string `json:"relationship"`
	Phone          string `json:"phone"`
	AlternatePhone string `json:"alternate_phone"`
	Occupation     string `json:"occupation"`
	IsPrimary      bool   `json:"is_primary"`
	CanPickup      bool   `json:"can_pickup"`
}

// StudentProfileResponse is the full 360° profile of a student.
type StudentProfileResponse struct {
	ID                int64          `json:"id"`
	UserID            int64          `json:"user_id"`
	FullName          string         `json:"full_name"`
	Email             string         `json:"email"`
	AdmissionNumber   string         `json:"admission_number"`
	RollNumber        string         `json:"roll_number"`
	GradeID           *int32         `json:"grade_id"`
	GradeName         *string        `json:"grade_name"`
	GradeCode         *string        `json:"grade_code"`
	SectionID         *int64         `json:"section_id"`
	SectionName       *string        `json:"section_name"`
	ClassName         *string        `json:"class_name"`
	RoomNumber        *string        `json:"room_number"`
	TermName          *string        `json:"term_name"`
	ClassTeacherName  *string        `json:"class_teacher_name"`
	ClassTeacherEmail *string        `json:"class_teacher_email"`
	DateOfBirth       *string        `json:"date_of_birth"`
	Gender            string         `json:"gender"`
	BloodGroup        string         `json:"blood_group"`
	EmergencyContact  string         `json:"emergency_contact"`
	Address           string         `json:"address"`
	EnrollmentStatus  string         `json:"enrollment_status"`
	EnrolledAt        string         `json:"enrolled_at"`
	CreatedAt         string         `json:"created_at"`
	Guardians         []GuardianInfo `json:"guardians"`
}

// GradeCount is the number of active students in a grade.
type GradeCount struct {
	GradeID    int32  `json:"grade_id"`
	GradeName  string `json:"grade_name"`
	GradeCode  string `json:"grade_code"`
	LevelOrder int32  `json:"level_order"`
	Count      int64  `json:"count"`
}

// StudentStatsResponse summarizes the institution's student body.
type StudentStatsResponse struct {
	Total       int64        `json:"total"`
	Active      int64        `json:"active"`
	Inactive    int64        `json:"inactive"`
	Graduated   int64        `json:"graduated"`
	Transferred int64        `json:"transferred"`
	Unplaced    int64        `json:"unplaced"` // active students without a grade
	ByGrade     []GradeCount `json:"by_grade"`
}
