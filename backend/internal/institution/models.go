package institution

// Institution is a campus tenant that users pick on the login screen. Every
// field is public directory information.
type Institution struct {
	ID          int32  `json:"id"`
	Name        string `json:"name"`
	ShortName   string `json:"shortName"`
	Code        string `json:"code"`
	Type        string `json:"type"`
	City        string `json:"city"`
	Campus      string `json:"campus"`
	Domain      string `json:"domain"`
	Established int32  `json:"established"`
	Motto       string `json:"motto"`
	Gradient    string `json:"gradient"`
}

// CreateInstitutionRequest is the payload for POST /api/v1/institutions: the
// institution and the administrator account it is registered with.
type CreateInstitutionRequest struct {
	Name        string `json:"name"`
	ShortName   string `json:"shortName"`
	Code        string `json:"code"`
	Type        string `json:"type"`
	City        string `json:"city"`
	Campus      string `json:"campus"`
	Domain      string `json:"domain"`
	Established int32  `json:"established"`
	Motto       string `json:"motto"`
	Gradient    string `json:"gradient"`

	AdminName     string `json:"adminName"`
	AdminEmail    string `json:"adminEmail"`
	AdminPassword string `json:"adminPassword"`
}
