package institution

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func validRequest() CreateInstitutionRequest {
	return CreateInstitutionRequest{
		Name: " Horizon Institute ", ShortName: "Horizon", Code: " hit-01 ", Type: "University",
		City: "Pune", Campus: "Main", Domain: " Horizon.EDU ", Established: 2015,
		AdminName: " Ada Admin ", AdminEmail: " Ada@Horizon.edu ", AdminPassword: "correct horse battery",
	}
}

func TestNormalizeAndValidate(t *testing.T) {
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	req := validRequest()
	if msg := normalizeAndValidate(&req, now); msg != "" {
		t.Fatalf("valid request rejected: %s", msg)
	}
	if req.Code != "HIT-01" || req.Domain != "horizon.edu" || req.AdminEmail != "ada@horizon.edu" || req.AdminName != "Ada Admin" {
		t.Errorf("normalized = %+v", req)
	}

	for name, mutate := range map[string]func(*CreateInstitutionRequest){
		"no name":        func(r *CreateInstitutionRequest) { r.Name = "" },
		"bad type":       func(r *CreateInstitutionRequest) { r.Type = "Castle" },
		"bad domain":     func(r *CreateInstitutionRequest) { r.Domain = "localhost" },
		"future year":    func(r *CreateInstitutionRequest) { r.Established = 2030 },
		"no admin":       func(r *CreateInstitutionRequest) { r.AdminName = "" },
		"bad email":      func(r *CreateInstitutionRequest) { r.AdminEmail = "ada at horizon" },
		"short password": func(r *CreateInstitutionRequest) { r.AdminPassword = "eleven char" },
		"long password":  func(r *CreateInstitutionRequest) { r.AdminPassword = strings.Repeat("p", maxAdminPasswordLen+1) },
		"blank password": func(r *CreateInstitutionRequest) { r.AdminPassword = strings.Repeat(" ", 20) },
		"long motto":     func(r *CreateInstitutionRequest) { r.Motto = strings.Repeat("m", 501) },
	} {
		t.Run(name, func(t *testing.T) {
			req := validRequest()
			mutate(&req)
			if msg := normalizeAndValidate(&req, now); msg == "" {
				t.Error("invalid request accepted")
			}
		})
	}
}

func TestMayRegister(t *testing.T) {
	req := func(secret string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		if secret != "" {
			r.Header.Set(platformSecretHeader, secret)
		}
		return r
	}
	open := &Handler{opts: Options{AllowSelfRegistration: true}}
	if !open.mayRegister(req("")) {
		t.Error("open registration refused")
	}
	closed := &Handler{opts: Options{PlatformAdminSecret: "s3cret"}}
	if closed.mayRegister(req("")) || closed.mayRegister(req("wrong")) {
		t.Error("closed registration allowed without the secret")
	}
	if !closed.mayRegister(req("s3cret")) {
		t.Error("closed registration refused the secret")
	}
	// No secret configured: closed to everyone, an empty header included
	locked := &Handler{}
	if locked.mayRegister(req("")) {
		t.Error("registration allowed with no secret configured")
	}
}

func TestDemoDomains(t *testing.T) {
	domains := DemoDomains()
	if len(domains) != len(defaultInstitutions) || domains[0] != "northgate.edu" {
		t.Errorf("demo domains = %q", domains)
	}
}
