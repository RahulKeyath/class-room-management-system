package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// EnvProduction is the APP_ENV value that turns on the production safeguards.
const EnvProduction = "production"

// DevJWTSecret is the fallback signing key; it must not be used outside local development.
const DevJWTSecret = "super-secret-jwt-key-for-dev-only"

// minJWTSecretBytes is the shortest signing key accepted in production (HS256's block size).
const minJWTSecretBytes = 32

// Config holds application-wide configuration values loaded from
// environment variables.
type Config struct {
	// Env is the deployment environment (APP_ENV): "development" or "production".
	Env string

	// DatabaseURL is the PostgreSQL connection string the API serves requests with.
	// Example: postgres://user:pass@localhost:5432/classroom_db?sslmode=disable
	DatabaseURL string

	// MigrationDatabaseURL connects as the schema owner to apply migrations;
	// it defaults to DatabaseURL. Set it when the API connects as a
	// restricted role such as crm_app.
	MigrationDatabaseURL string

	// Port is the HTTP port the API server listens on.
	Port string

	// JWTSecret signs and verifies authentication tokens.
	JWTSecret string

	// EnableDemoSeed seeds the demo institutions, accounts and records at startup.
	EnableDemoSeed bool

	// AllowSelfRegistration lets anyone register an institution from the sign-in screen.
	AllowSelfRegistration bool

	// PlatformAdminSecret, when set, lets a caller presenting it register
	// institutions even with self-registration turned off.
	PlatformAdminSecret string

	// AllowedOrigins are the browser origins allowed to call the API (CORS).
	// In development any localhost origin is allowed as well.
	AllowedOrigins []string

	// TrustProxy takes the client address from X-Forwarded-For (its last
	// entry, as added by the proxy in front) instead of the connection.
	TrustProxy bool

	// AllowInsecureDB permits sslmode=disable in production, for a database
	// reached over a private network or sidecar.
	AllowInsecureDB bool

	// Database pool sizing.
	DBMaxConns int32
	DBMinConns int32

	// DBStatementTimeout is the longest PostgreSQL runs any one statement of
	// the API's before cancelling it, so a runaway query cannot hold a pooled
	// connection after its request has given up; 0 turns it off.
	DBStatementTimeout time.Duration

	// RequestTimeout bounds how long a request may run.
	RequestTimeout time.Duration

	// AuditRetentionMonths is how many whole months of audit trail are kept
	// before a month is dropped (AUDIT_RETENTION_MONTHS); 0 keeps everything.
	AuditRetentionMonths int

	// StorageDir is the directory uploaded files are kept in (STORAGE_DIR).
	// Nothing outside it is ever read or written for a file.
	StorageDir string

	// MaxUploadBytes bounds one uploaded file (MAX_UPLOAD_BYTES), at most
	// MaxUploadCeiling, the largest file_objects holds.
	MaxUploadBytes int64

	// MaxInstitutionStorageBytes is how much an institution's live files
	// (pending and attached) may hold in all (MAX_INSTITUTION_STORAGE_MB, in
	// MiB); 0 is no limit.
	MaxInstitutionStorageBytes int64

	// FileTransferTimeout bounds an upload or download, which may take
	// longer than RequestTimeout on a slow link
	// (FILE_TRANSFER_TIMEOUT_SECONDS); 0 is RequestTimeout.
	FileTransferTimeout time.Duration
}

// MaxUploadCeiling is the largest file the schema holds (file_objects.byte_size).
const MaxUploadCeiling int64 = 20 << 20

// Load reads configuration from environment variables, falling back
// to sensible defaults for local development.
func Load() Config {
	env := strings.ToLower(getEnv("APP_ENV", "development"))
	production := env == EnvProduction

	databaseURL := getEnv("DATABASE_URL", "postgres://crm_user:crm_password@localhost:5433/classroom_db?sslmode=disable")
	return Config{
		Env:                   env,
		DatabaseURL:           databaseURL,
		MigrationDatabaseURL:  getEnv("MIGRATION_DATABASE_URL", databaseURL),
		Port:                  getEnv("PORT", "8000"),
		JWTSecret:             getEnv("JWT_SECRET", DevJWTSecret),
		EnableDemoSeed:        getBool("ENABLE_DEMO_SEED", !production),
		AllowSelfRegistration: getBool("ALLOW_SELF_REGISTRATION", !production),
		PlatformAdminSecret:   os.Getenv("PLATFORM_ADMIN_SECRET"),
		AllowedOrigins:        getList("CORS_ALLOWED_ORIGINS"),
		TrustProxy:            getBool("TRUST_PROXY", false),
		AllowInsecureDB:       getBool("ALLOW_INSECURE_DB", false),
		DBMaxConns:            int32(getInt("DB_MAX_CONNS", 25)),
		DBMinConns:            int32(getInt("DB_MIN_CONNS", 2)),
		DBStatementTimeout:    time.Duration(getInt("DB_STATEMENT_TIMEOUT_SECONDS", 30)) * time.Second,
		RequestTimeout:        time.Duration(getInt("REQUEST_TIMEOUT_SECONDS", 30)) * time.Second,
		AuditRetentionMonths:  getInt("AUDIT_RETENTION_MONTHS", 24),

		StorageDir:                 getEnv("STORAGE_DIR", "./data/storage"),
		MaxUploadBytes:             getInt64("MAX_UPLOAD_BYTES", MaxUploadCeiling),
		MaxInstitutionStorageBytes: getInt64("MAX_INSTITUTION_STORAGE_MB", 5120) << 20,
		FileTransferTimeout:        time.Duration(getInt("FILE_TRANSFER_TIMEOUT_SECONDS", 300)) * time.Second,
	}
}

// IsProduction reports whether the production safeguards apply.
func (c Config) IsProduction() bool {
	return c.Env == EnvProduction
}

// Validate returns every reason the configuration is unsafe to run with. In
// production a weak signing key, an unencrypted database connection or an
// open CORS policy stops the server from starting.
func (c Config) Validate() error {
	var problems []error
	if c.DBMaxConns < 1 || c.DBMinConns < 0 || c.DBMinConns > c.DBMaxConns {
		problems = append(problems, fmt.Errorf("DB_MIN_CONNS (%d) and DB_MAX_CONNS (%d) are out of range", c.DBMinConns, c.DBMaxConns))
	}
	if c.RequestTimeout <= 0 {
		problems = append(problems, errors.New("REQUEST_TIMEOUT_SECONDS must be positive"))
	}
	if c.DBStatementTimeout < 0 {
		problems = append(problems, errors.New("DB_STATEMENT_TIMEOUT_SECONDS must not be negative"))
	}
	if c.AuditRetentionMonths < 0 {
		problems = append(problems, errors.New("AUDIT_RETENTION_MONTHS must not be negative (0 keeps the audit trail forever)"))
	}
	if strings.TrimSpace(c.StorageDir) == "" {
		problems = append(problems, errors.New("STORAGE_DIR must name the directory uploaded files are kept in"))
	}
	if c.MaxUploadBytes <= 0 || c.MaxUploadBytes > MaxUploadCeiling {
		problems = append(problems, fmt.Errorf("MAX_UPLOAD_BYTES must be between 1 and %d", MaxUploadCeiling))
	}
	if c.MaxInstitutionStorageBytes < 0 {
		problems = append(problems, errors.New("MAX_INSTITUTION_STORAGE_MB must not be negative (0 is no limit)"))
	}
	if c.FileTransferTimeout < 0 {
		problems = append(problems, errors.New("FILE_TRANSFER_TIMEOUT_SECONDS must not be negative"))
	}
	for _, origin := range c.AllowedOrigins {
		if origin == "*" {
			problems = append(problems, errors.New("CORS_ALLOWED_ORIGINS must list origins, not *"))
			continue
		}
		if u, err := url.Parse(origin); err != nil || u.Scheme == "" || u.Host == "" || (u.Path != "" && u.Path != "/") {
			problems = append(problems, fmt.Errorf("CORS_ALLOWED_ORIGINS entry %q is not an origin like https://portal.example.edu", origin))
		}
	}

	if c.IsProduction() {
		switch {
		case c.JWTSecret == "" || c.JWTSecret == DevJWTSecret:
			problems = append(problems, errors.New("JWT_SECRET must be set to a private key"))
		case len(c.JWTSecret) < minJWTSecretBytes:
			problems = append(problems, fmt.Errorf("JWT_SECRET must be at least %d bytes", minJWTSecretBytes))
		}
		for name, raw := range map[string]string{"DATABASE_URL": c.DatabaseURL, "MIGRATION_DATABASE_URL": c.MigrationDatabaseURL} {
			if !c.AllowInsecureDB && sslDisabled(raw) {
				problems = append(problems, fmt.Errorf("%s uses sslmode=disable; enable TLS or set ALLOW_INSECURE_DB=true for a private network", name))
			}
		}
		if len(c.AllowedOrigins) == 0 {
			problems = append(problems, errors.New("CORS_ALLOWED_ORIGINS must list the portal's origins"))
		}
	}
	return errors.Join(problems...)
}

// sslDisabled reports whether a connection string turns TLS off, in URL or keyword/value form.
func sslDisabled(dsn string) bool {
	if u, err := url.Parse(dsn); err == nil && u.Scheme != "" {
		return strings.EqualFold(u.Query().Get("sslmode"), "disable")
	}
	for _, field := range strings.Fields(dsn) {
		if key, value, ok := strings.Cut(field, "="); ok && key == "sslmode" {
			return strings.EqualFold(strings.Trim(value, `'"`), "disable")
		}
	}
	return false
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getBool(key string, fallback bool) bool {
	v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key)))
	if err != nil {
		return fallback
	}
	return v
}

func getInt(key string, fallback int) int {
	v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	if err != nil {
		return fallback
	}
	return v
}

func getInt64(key string, fallback int64) int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(key)), 10, 64)
	if err != nil {
		return fallback
	}
	return v
}

func getList(key string) []string {
	var out []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, strings.TrimRight(item, "/"))
		}
	}
	return out
}
