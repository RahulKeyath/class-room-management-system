package staff

// StaffFields are the staff details shared by onboarding and update.
type StaffFields struct {
	FullName         string `json:"full_name"`
	EmployeeID       string `json:"employee_id"`
	Designation      string `json:"designation"`
	Qualification    string `json:"qualification"`
	Specialization   string `json:"specialization"`
	DepartmentID     *int32 `json:"department_id"`
	JoiningDate      string `json:"joining_date"` // "YYYY-MM-DD", defaults to today on onboarding
	EmploymentType   string `json:"employment_type"`
	Phone            string `json:"phone"`
	EmergencyContact string `json:"emergency_contact"`
	Address          string `json:"address"`
	Status           string `json:"status"`
}

// CreateStaffRequest is the payload for onboarding a staff member. An account
// with the email is linked if it exists in the institution with the same role,
// otherwise created.
type CreateStaffRequest struct {
	StaffFields
	Email string `json:"email"`
	// Role is the key of any active role of the institution other than the
	// learner roles ("teacher" when empty). A role that administers access
	// takes the matching system permission to hand out (see rbac.MayAssign).
	Role string `json:"role"`
}

// UpdateStaffRequest is the payload for updating a staff member; every field is
// replaced, so a missing department_id clears the department. The email is
// the account's sign-in identity and is not changed here. A role, when given,
// moves the account to it (as CreateStaffRequest's) and signs it out
// everywhere; when empty the account keeps its role.
type UpdateStaffRequest struct {
	StaffFields
	Role string `json:"role,omitempty"`
}

// StaffListItem is a staff member as listed in the directory, with their
// current-term teaching workload.
type StaffListItem struct {
	ID                   int64    `json:"id"`
	UserID               int64    `json:"user_id"`
	FullName             string   `json:"full_name"`
	Email                string   `json:"email"`
	Role                 string   `json:"role"`
	EmployeeID           string   `json:"employee_id"`
	Designation          string   `json:"designation"`
	DepartmentID         *int32   `json:"department_id"`
	DepartmentName       *string  `json:"department_name"`
	EmploymentType       string   `json:"employment_type"`
	Phone                string   `json:"phone"`
	JoiningDate          string   `json:"joining_date"`
	Status               string   `json:"status"`
	HomeroomSections     []string `json:"homeroom_sections"` // e.g. "G10-A"
	AssignedCoursesCount int64    `json:"assigned_courses_count"`
	WeeklyPeriods        int32    `json:"weekly_periods"`
}

// StaffListResponse is one page of the staff directory.
type StaffListResponse struct {
	Items []StaffListItem `json:"items"`
	Total int64           `json:"total"`
	Page  int32           `json:"page"`
	Limit int32           `json:"limit"`
}

// StaffStatsResponse summarizes the institution's workforce and how much of the
// current term's timetable has a teacher.
type StaffStatsResponse struct {
	Total             int64 `json:"total"`
	Active            int64 `json:"active"`
	OnLeave           int64 `json:"on_leave"`
	Resigned          int64 `json:"resigned"`
	Retired           int64 `json:"retired"`
	ActiveTeachers    int64 `json:"active_teachers"`
	Departments       int64 `json:"departments"`
	ActiveSections    int64 `json:"active_sections"`
	CoveredSections   int64 `json:"covered_sections"` // active sections with at least one subject assigned
	ActiveAssignments int64 `json:"active_assignments"`
}

// HomeroomItem is a section the staff member is class teacher of.
type HomeroomItem struct {
	SectionID     int64  `json:"section_id"`
	ClassName     string `json:"class_name"`
	SectionName   string `json:"section_name"`
	RoomNumber    string `json:"room_number"`
	GradeName     string `json:"grade_name"`
	GradeCode     string `json:"grade_code"`
	TermID        int32  `json:"term_id"`
	TermName      string `json:"term_name"`
	IsCurrentTerm bool   `json:"is_current_term"`
	EnrolledCount int64  `json:"enrolled_count"`
}

// CourseAssignmentItem is a subject a teacher teaches to a section in a term.
type CourseAssignmentItem struct {
	ID             int64  `json:"id"`
	AcademicTermID int32  `json:"academic_term_id"`
	TermName       string `json:"term_name"`
	IsCurrentTerm  bool   `json:"is_current_term"`
	CourseID       int32  `json:"course_id"`
	CourseName     string `json:"course_name"`
	CourseCode     string `json:"course_code"`
	SectionID      int64  `json:"section_id"`
	ClassName      string `json:"class_name"`
	SectionName    string `json:"section_name"`
	GradeName      string `json:"grade_name"`
	GradeCode      string `json:"grade_code"`
	TeacherID      int64  `json:"teacher_id"`
	PeriodsPerWeek int32  `json:"periods_per_week"`
	Status         string `json:"status"`
}

// StaffProfileResponse is the full 360° profile of a staff member.
type StaffProfileResponse struct {
	ID               int64                  `json:"id"`
	UserID           int64                  `json:"user_id"`
	FullName         string                 `json:"full_name"`
	Email            string                 `json:"email"`
	Role             string                 `json:"role"`
	EmployeeID       string                 `json:"employee_id"`
	Designation      string                 `json:"designation"`
	Qualification    string                 `json:"qualification"`
	Specialization   string                 `json:"specialization"`
	DepartmentID     *int32                 `json:"department_id"`
	DepartmentName   *string                `json:"department_name"`
	JoiningDate      string                 `json:"joining_date"`
	EmploymentType   string                 `json:"employment_type"`
	Phone            string                 `json:"phone"`
	EmergencyContact string                 `json:"emergency_contact"`
	Address          string                 `json:"address"`
	Status           string                 `json:"status"`
	CreatedAt        string                 `json:"created_at"`
	Homerooms        []HomeroomItem         `json:"homerooms"`
	Courses          []CourseAssignmentItem `json:"courses"`
}

// AssignCourseRequest is the payload for assigning a subject to a teacher. The
// term defaults to the section's own term; when given it must match it.
type AssignCourseRequest struct {
	CourseID       int32  `json:"course_id"`
	SectionID      int64  `json:"section_id"`
	AcademicTermID *int32 `json:"academic_term_id"`
	PeriodsPerWeek int32  `json:"periods_per_week"` // defaults to 4
}

// CreateCourseRequest is the payload for adding a subject to the course catalog.
type CreateCourseRequest struct {
	Name         string   `json:"name"`
	Code         string   `json:"code"`
	DepartmentID *int32   `json:"department_id"`
	Description  string   `json:"description"`
	Credits      *float64 `json:"credits"` // defaults to 1.0
	Status       string   `json:"status"`
}

// CourseResponse is a subject in the course catalog.
type CourseResponse struct {
	ID                int32   `json:"id"`
	Name              string  `json:"name"`
	Code              string  `json:"code"`
	DepartmentID      *int32  `json:"department_id"`
	DepartmentName    *string `json:"department_name"`
	Description       string  `json:"description"`
	Credits           float64 `json:"credits"`
	Status            string  `json:"status"`
	ActiveAssignments int64   `json:"active_assignments"` // in the current term
	CreatedAt         string  `json:"created_at"`
}
