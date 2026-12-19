package config

import (
	"strings"
	"testing"
	"time"
)

func validProduction() Config {
	return Config{
		Env:                  EnvProduction,
		DatabaseURL:          "postgres://crm_app:pw@db.internal:5432/classroom?sslmode=require",
		MigrationDatabaseURL: "postgres://crm_owner:pw@db.internal:5432/classroom?sslmode=verify-full",
		JWTSecret:            strings.Repeat("k", 48),
		AllowedOrigins:       []string{"https://portal.example.edu"},
		DBMaxConns:           25,
		DBMinConns:           2,
		RequestTimeout:       30 * time.Second,
		StorageDir:           "/var/lib/crm/storage",
		MaxUploadBytes:       MaxUploadCeiling,
	}
}

func TestValidateProduction(t *testing.T) {
	if err := validProduction().Validate(); err != nil {
		t.Fatalf("valid production config rejected: %v", err)
	}
	tests := map[string]func(*Config){
		"dev secret":       func(c *Config) { c.JWTSecret = DevJWTSecret },
		"empty secret":     func(c *Config) { c.JWTSecret = "" },
		"short secret":     func(c *Config) { c.JWTSecret = "short" },
		"no TLS":           func(c *Config) { c.DatabaseURL = "postgres://u:p@db/x?sslmode=disable" },
		"no TLS (keyword)": func(c *Config) { c.MigrationDatabaseURL = "host=db user=u sslmode=disable" },
		"no origins":       func(c *Config) { c.AllowedOrigins = nil },
		"wildcard origin":  func(c *Config) { c.AllowedOrigins = []string{"*"} },
		"origin with path": func(c *Config) { c.AllowedOrigins = []string{"https://portal.example.edu/app"} },
		"pool sizes":       func(c *Config) { c.DBMinConns = 30 },
		"audit retention":  func(c *Config) { c.AuditRetentionMonths = -1 },
		"no storage dir":   func(c *Config) { c.StorageDir = " " },
		"no upload size":   func(c *Config) { c.MaxUploadBytes = 0 },
		"upload too large": func(c *Config) { c.MaxUploadBytes = MaxUploadCeiling + 1 },
		"storage quota":    func(c *Config) { c.MaxInstitutionStorageBytes = -1 },
		"transfer timeout": func(c *Config) { c.FileTransferTimeout = -time.Second },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			c := validProduction()
			mutate(&c)
			if err := c.Validate(); err == nil {
				t.Error("unsafe config accepted")
			}
		})
	}

	c := validProduction()
	c.DatabaseURL = "postgres://u:p@sidecar/x?sslmode=disable"
	c.MigrationDatabaseURL = c.DatabaseURL
	c.AllowInsecureDB = true
	if err := c.Validate(); err != nil {
		t.Errorf("ALLOW_INSECURE_DB was not honoured: %v", err)
	}
}

func TestValidateDevelopmentIsLenient(t *testing.T) {
	c := Config{
		Env: "development", JWTSecret: DevJWTSecret, DatabaseURL: "postgres://x?sslmode=disable", DBMaxConns: 5, RequestTimeout: time.Second,
		StorageDir: "./data/storage", MaxUploadBytes: 1 << 20,
	}
	if err := c.Validate(); err != nil {
		t.Errorf("development config rejected: %v", err)
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("ENABLE_DEMO_SEED", "")
	t.Setenv("ALLOW_SELF_REGISTRATION", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", " https://a.example.edu/ , https://b.example.edu ")
	c := Load()
	if c.EnableDemoSeed || c.AllowSelfRegistration {
		t.Errorf("production defaults: demo seed %v, self-registration %v", c.EnableDemoSeed, c.AllowSelfRegistration)
	}
	if len(c.AllowedOrigins) != 2 || c.AllowedOrigins[0] != "https://a.example.edu" {
		t.Errorf("origins = %q", c.AllowedOrigins)
	}
	if c.MigrationDatabaseURL != c.DatabaseURL {
		t.Error("migration URL does not default to the database URL")
	}
	if c.AuditRetentionMonths != 24 {
		t.Errorf("audit retention defaults to %d months, want 24", c.AuditRetentionMonths)
	}
	if c.StorageDir != "./data/storage" || c.MaxUploadBytes != 20<<20 || c.MaxInstitutionStorageBytes != 5120<<20 || c.FileTransferTimeout != 5*time.Minute {
		t.Errorf("storage defaults: dir %q, upload %d, quota %d, transfer %s", c.StorageDir, c.MaxUploadBytes, c.MaxInstitutionStorageBytes, c.FileTransferTimeout)
	}
	t.Setenv("MAX_INSTITUTION_STORAGE_MB", "0")
	t.Setenv("MAX_UPLOAD_BYTES", "1048576")
	if c := Load(); c.MaxInstitutionStorageBytes != 0 || c.MaxUploadBytes != 1<<20 {
		t.Errorf("storage overrides: quota %d, upload %d", c.MaxInstitutionStorageBytes, c.MaxUploadBytes)
	}
	t.Setenv("AUDIT_RETENTION_MONTHS", "0")
	if got := Load().AuditRetentionMonths; got != 0 {
		t.Errorf("AUDIT_RETENTION_MONTHS=0 read as %d", got)
	}

	t.Setenv("APP_ENV", "development")
	if c := Load(); !c.EnableDemoSeed || !c.AllowSelfRegistration {
		t.Errorf("development defaults: demo seed %v, self-registration %v", c.EnableDemoSeed, c.AllowSelfRegistration)
	}
	t.Setenv("ENABLE_DEMO_SEED", "false")
	if Load().EnableDemoSeed {
		t.Error("ENABLE_DEMO_SEED=false ignored")
	}
}
