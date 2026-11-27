package auth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// ErrInvalidCredentials is returned when a login cannot be authenticated.
var ErrInvalidCredentials = errors.New("invalid email or password")

// ErrUserNotFound is returned when a token's user no longer exists or is not active.
var ErrUserNotFound = errors.New("user not found")

const statusActive = "active"

// sessionTTL is how long a validated session is trusted before its account is
// read again: the longest a suspension or revocation takes to bite.
const sessionTTL = 30 * time.Second

// maxCachedSessions bounds the session cache's memory (an entry is about a
// hundred bytes): room for every account active at once across a large
// deployment, so a busy morning does not churn it.
const maxCachedSessions = 100_000

// sessionLookupTimeout bounds a shared read of an account, which runs apart
// from the cancellation of the requests waiting on it.
const sessionLookupTimeout = 5 * time.Second

// dummyHash is verified against when an account has no usable password, so
// unknown emails take as long to reject as wrong passwords.
var dummyHash = sync.OnceValue(func() string {
	hash, err := HashPassword("timing-equalizer")
	if err != nil {
		log.Printf("⚠️ Warning: could not create dummy password hash: %v", err)
	}
	return hash
})

// HashPassword derives an argon2id hash of the given password.
func HashPassword(password string) (string, error) {
	hash, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}
	return hash, nil
}

// VerifyPassword reports whether password matches the argon2id hash.
func VerifyPassword(password, hash string) bool {
	match, err := argon2id.ComparePasswordAndHash(password, hash)
	return err == nil && match
}

// Service encapsulates the business logic for authentication.
type Service struct {
	q         *db.Queries
	jwtSecret string

	mu       sync.Mutex
	sessions map[int64]cachedSession
	// The cache's capacity: maxCachedSessions, smaller in tests
	maxSessions int
	// Bumped by every revocation. A read begun before one is neither cached
	// nor shared with later requests, as it may predate the revocation.
	// Revocations are rare, so the reads this costs other accounts are too.
	epoch uint64
	// Concurrent cache misses for one account share a single read
	lookups singleflight.Group
	// Reads an account's session; GetUserSession outside tests
	loadSession func(ctx context.Context, userID int64) (db.GetUserSessionRow, error)
	now         func() time.Time
}

type cachedSession struct {
	session db.GetUserSessionRow
	expires time.Time
}

// NewService creates a new auth service.
func NewService(pool *pgxpool.Pool, jwtSecret string) *Service {
	q := db.New(pool)
	return &Service{
		q:           q,
		jwtSecret:   jwtSecret,
		sessions:    make(map[int64]cachedSession),
		maxSessions: maxCachedSessions,
		loadSession: q.GetUserSession,
		now:         time.Now,
	}
}

// Login verifies the credentials and issues a signed JWT.
func (s *Service) Login(ctx context.Context, email, password string) (*LoginResponse, error) {
	row, err := s.q.GetLoginUserByEmail(ctx, strings.ToLower(strings.TrimSpace(email)))
	if errors.Is(err, pgx.ErrNoRows) {
		VerifyPassword(password, dummyHash())
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch user: %w", err)
	}

	// Users from before authentication, and accounts awaiting their first
	// password, have no password hash
	if row.PasswordHash == "" {
		VerifyPassword(password, dummyHash())
		return nil, ErrInvalidCredentials
	}
	if !VerifyPassword(password, row.PasswordHash) {
		return nil, ErrInvalidCredentials
	}
	if row.Status != statusActive || !row.InstitutionID.Valid || !row.RoleID.Valid {
		return nil, ErrInvalidCredentials
	}

	token, err := GenerateToken(Claims{
		UserID:        row.ID,
		InstitutionID: row.InstitutionID.Int32,
		RoleID:        row.RoleID.Int32,
		RoleSlug:      row.Role,
		Email:         row.Email,
		TokenVersion:  row.TokenVersion,
	}, s.jwtSecret)
	if err != nil {
		return nil, err
	}

	institution, err := s.institutionBrief(ctx, row.InstitutionID.Int32)
	if err != nil {
		return nil, err
	}
	return &LoginResponse{
		Token: token,
		User: UserResponse{
			ID:            strconv.FormatInt(row.ID, 10),
			Name:          row.FullName,
			Email:         row.Email,
			Role:          row.Role,
			Title:         row.Title,
			Department:    row.Department,
			InstitutionID: row.InstitutionID.Int32,
			Institution:   institution,
		},
	}, nil
}

// GetProfile returns the profile of an active user.
func (s *Service) GetProfile(ctx context.Context, id int64) (*UserResponse, error) {
	row, err := s.q.GetUserByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch user: %w", err)
	}
	if row.Status != statusActive {
		return nil, ErrUserNotFound
	}
	institution, err := s.institutionBrief(ctx, row.InstitutionID.Int32)
	if err != nil {
		return nil, err
	}
	return &UserResponse{
		ID:            strconv.FormatInt(row.ID, 10),
		Name:          row.FullName,
		Email:         row.Email,
		Role:          row.Role,
		Title:         row.Title,
		Department:    row.Department,
		InstitutionID: row.InstitutionID.Int32,
		Institution:   institution,
	}, nil
}

func (s *Service) institutionBrief(ctx context.Context, id int32) (*InstitutionBrief, error) {
	inst, err := s.q.GetInstitutionBrief(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch institution: %w", err)
	}
	return &InstitutionBrief{ID: inst.ID, Name: inst.Name, ShortName: inst.ShortName}, nil
}

// ValidateSession implements SessionValidator: the token's account must still
// be active, in the token's institution and role, at the token's version.
// Accounts are re-read at most every sessionTTL.
func (s *Service) ValidateSession(ctx context.Context, claims *Claims) error {
	session, err := s.session(ctx, claims.UserID, claims.InstitutionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSessionRevoked
	}
	if err != nil {
		return err
	}
	if session.Status != statusActive ||
		!session.InstitutionID.Valid || session.InstitutionID.Int32 != claims.InstitutionID ||
		session.Role != claims.RoleSlug ||
		session.TokenVersion != claims.TokenVersion {
		return ErrSessionRevoked
	}
	return nil
}

// session is the account's session, from the cache while it is fresh. On a
// miss, concurrent requests for the account share one read: a burst of a
// cold account's requests costs the database one query, not one each. The
// read runs in the request's tenant scope, so only requests in the same
// institution share it.
func (s *Service) session(ctx context.Context, userID int64, institutionID int32) (db.GetUserSessionRow, error) {
	now := s.now()
	s.mu.Lock()
	cached, ok := s.sessions[userID]
	epoch := s.epoch
	s.mu.Unlock()
	if ok && now.Before(cached.expires) {
		return cached.session, nil
	}

	// The epoch in the key keeps a request made after a revocation from joining
	// a read begun before it
	key := strconv.FormatInt(userID, 10) + "/" + strconv.FormatInt(int64(institutionID), 10) + "/" + strconv.FormatUint(epoch, 10)
	v, err, _ := s.lookups.Do(key, func() (any, error) {
		// Other requests wait on this read too, so one leaving early must not cancel it
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sessionLookupTimeout)
		defer cancel()
		session, err := s.loadSession(lctx, userID)
		if err != nil {
			return session, err
		}
		s.cache(userID, session, epoch)
		return session, nil
	})
	session, _ := v.(db.GetUserSessionRow)
	return session, err
}

// cache keeps a session read at epoch, unless a revocation has happened since.
// At capacity it drops the expired entries, then, if it is still full, a tenth
// of the rest, rather than emptying the cache and sending every active
// account to the database at once.
func (s *Service) cache(userID int64, session db.GetUserSessionRow, epoch uint64) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.epoch != epoch {
		return
	}
	if _, ok := s.sessions[userID]; !ok && len(s.sessions) >= s.maxSessions {
		for id, c := range s.sessions {
			if !now.Before(c.expires) {
				delete(s.sessions, id)
			}
		}
		if len(s.sessions) >= s.maxSessions {
			evict := max(s.maxSessions/10, 1)
			// Map order is arbitrary, so this sheds an arbitrary tenth
			for id := range s.sessions {
				if evict == 0 {
					break
				}
				delete(s.sessions, id)
				evict--
			}
		}
	}
	s.sessions[userID] = cachedSession{session: session, expires: now.Add(sessionTTL)}
}

// RevokeSessions invalidates every token issued to the account so far. Call
// it whenever an account's password, role or status changes. It takes effect
// at once: the account's cached session is dropped, and no read begun before
// the revocation is cached or shared with requests made after it.
func (s *Service) RevokeSessions(ctx context.Context, userID int64) error {
	if err := s.q.BumpUserTokenVersion(ctx, userID); err != nil {
		return fmt.Errorf("failed to revoke sessions: %w", err)
	}
	s.dropSession(userID)
	return nil
}

// dropSession forgets the account's cached session, and every read of an
// account under way, once its tokens have been revoked in the database.
func (s *Service) dropSession(userID int64) {
	s.mu.Lock()
	delete(s.sessions, userID)
	s.epoch++
	s.mu.Unlock()
}

// SeedUsers gives each of the demo institutions (those on demoDomains) the
// demo personas on its own domain. No other institution ever gets them, as
// their passwords are public. Accounts that already have a password are left
// untouched, so restarting the API does not reset them.
func (s *Service) SeedUsers(ctx context.Context, demoDomains []string) error {
	institutions, err := s.q.ListDemoInstitutionDomains(ctx, demoDomains)
	if err != nil {
		return fmt.Errorf("failed to list institutions: %w", err)
	}

	for _, inst := range institutions {
		for _, p := range demoPersonas {
			if err := s.seedPersona(ctx, inst, p); err != nil {
				return fmt.Errorf("failed to seed %s@%s: %w", p.LocalPart, inst.Domain, err)
			}
		}
	}
	return nil
}

func (s *Service) seedPersona(ctx context.Context, inst db.ListDemoInstitutionDomainsRow, p demoPersona) error {
	email := p.LocalPart + "@" + inst.Domain

	existing, err := s.q.GetUserByEmail(ctx, email)
	if err == nil && existing.PasswordHash != "" {
		return nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	roleID, err := s.q.GetRoleIDByInstitutionAndSlug(ctx, db.GetRoleIDByInstitutionAndSlugParams{
		InstitutionID: inst.ID,
		Slug:          p.RoleSlug,
	})
	// Institutions may delete non-system roles, leaving nothing to attach the persona to
	if errors.Is(err, pgx.ErrNoRows) {
		log.Printf("⚠️ Skipping demo user %s: institution %d has no %q role", email, inst.ID, p.RoleSlug)
		return nil
	}
	if err != nil {
		return err
	}

	hash, err := HashPassword(p.Password)
	if err != nil {
		return err
	}

	_, err = s.q.CreateUser(ctx, db.CreateUserParams{
		InstitutionID: pgtype.Int4{Int32: inst.ID, Valid: true},
		RoleID:        pgtype.Int4{Int32: roleID, Valid: true},
		Email:         email,
		PasswordHash:  hash,
		FullName:      p.Name,
		Title:         p.Title,
		Department:    p.Department,
		Status:        statusActive,
		Role:          p.RoleSlug,
	})
	return err
}
