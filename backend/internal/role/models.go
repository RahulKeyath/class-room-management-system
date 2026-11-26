package role

// Department is a grouping of roles (and staff and courses) in one institution.
type Department struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

// Permission is an entry in the platform-wide permission catalog.
type Permission struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
}

// RoleDetail is the full role representation returned to administrators,
// including its granted permission IDs.
type RoleDetail struct {
	ID             int32    `json:"id"`
	Name           string   `json:"name"`
	Slug           string   `json:"slug"`
	DepartmentName string   `json:"department"`
	Description    string   `json:"description"`
	Status         string   `json:"status"`
	IsSystem       bool     `json:"isSystem"`
	Color          string   `json:"color"`
	IconName       string   `json:"iconName"`
	Permissions    []string `json:"permissions"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
	InstitutionID  int32    `json:"institutionId"`
}

// PublicRole is what the sign-in screen may know of a role: enough to show
// it, nothing of what it grants.
type PublicRole struct {
	ID             int32  `json:"id"`
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	DepartmentName string `json:"department"`
	Description    string `json:"description"`
	Color          string `json:"color"`
	IconName       string `json:"iconName"`
	InstitutionID  int32  `json:"institutionId"`
}

// RoleRequest is the JSON body for creating (POST) or updating (PUT) an
// institutional role. The institution is always the signed-in one; an
// institutionId in the body is ignored.
type RoleRequest struct {
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Department  string   `json:"department"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Color       string   `json:"color"`
	IconName    string   `json:"iconName"`
	Permissions []string `json:"permissions"`
}

// DepartmentRequest is the JSON body for creating or renaming a department.
type DepartmentRequest struct {
	Name string `json:"name"`
}
