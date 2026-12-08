package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// roleCacheTTL is how long a role's grants are trusted before they are read
// again. Edits made through this process invalidate the role at once (see
// InvalidateRole); the TTL bounds how long another replica of the API can
// serve a role's grants from before an edit.
const roleCacheTTL = 30 * time.Second

// maxCachedRoles bounds the role cache. Grants are cached per role, not per
// account: a deployment of 500 institutions has a few thousand roles however
// many students they enrol, so this is room for every one of them.
const maxCachedRoles = 50_000

// cachedRole is a role's grants as last read.
type cachedRole struct {
	institutionID int32
	slug          string
	active        bool
	perms         rbac.Set
	expires       time.Time
}

// RolePermissions returns what the institution's role grants, from the cache
// while it is fresh: no query on a hit. A role that is missing, inactive or of
// another institution grants nothing and fails with ErrSessionRevoked, so a
// token naming it is refused. On a miss, concurrent requests for the role
// share one read. It implements SessionValidator.
func (s *Service) RolePermissions(ctx context.Context, institutionID, roleID int32) (rbac.Set, error) {
	role, err := s.role(ctx, institutionID, roleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSessionRevoked
	}
	if err != nil {
		return nil, err
	}
	if !role.active || role.institutionID != institutionID {
		return nil, ErrSessionRevoked
	}
	return role.perms, nil
}

func (s *Service) role(ctx context.Context, institutionID, roleID int32) (cachedRole, error) {
	now := s.now()
	s.roleMu.RLock()
	cached, ok := s.roles[roleID]
	epoch := s.roleEpoch
	s.roleMu.RUnlock()
	if ok && now.Before(cached.expires) && cached.institutionID == institutionID {
		return cached, nil
	}

	// The read runs in the request's tenant scope, so only requests in the same
	// institution share it; the epoch keeps a request made after an edit from
	// joining a read begun before it
	key := strconv.FormatInt(int64(roleID), 10) + "/" + strconv.FormatInt(int64(institutionID), 10) + "/" + strconv.FormatUint(epoch, 10)
	v, err, _ := s.roleLookups.Do(key, func() (any, error) {
		// Other requests wait on this read too, so one leaving early must not cancel it
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sessionLookupTimeout)
		defer cancel()
		row, err := s.loadRole(tenant.WithInstitution(lctx, institutionID), roleID, institutionID)
		if err != nil {
			return cachedRole{}, err
		}
		role := cachedRole{
			institutionID: row.InstitutionID,
			slug:          row.Slug,
			active:        row.Status == statusActive,
			perms:         rbac.NewSet(row.Permissions...),
		}
		s.cacheRole(roleID, role, epoch)
		return role, nil
	})
	role, _ := v.(cachedRole)
	return role, err
}

// cacheRole keeps a role read at epoch, unless it has been invalidated since.
func (s *Service) cacheRole(roleID int32, role cachedRole, epoch uint64) {
	now := s.now()
	s.roleMu.Lock()
	defer s.roleMu.Unlock()
	if s.roleEpoch != epoch {
		return
	}
	if s.roles == nil {
		s.roles = make(map[int32]cachedRole)
	}
	if _, ok := s.roles[roleID]; !ok && len(s.roles) >= maxCachedRoles {
		for id, c := range s.roles {
			if !now.Before(c.expires) {
				delete(s.roles, id)
			}
		}
		// Past capacity with every entry live: shed an arbitrary tenth
		for id := range s.roles {
			if len(s.roles) < maxCachedRoles-maxCachedRoles/10 {
				break
			}
			delete(s.roles, id)
		}
	}
	role.expires = now.Add(roleCacheTTL)
	s.roles[roleID] = role
}

// InvalidateRole forgets a role's cached grants, and the cached sessions of
// the accounts holding it, so the next request by any of them reads both
// again. Call it whenever a role's grants, status or key change; no read
// begun before the call is cached or shared after it.
func (s *Service) InvalidateRole(roleID int32) {
	s.roleMu.Lock()
	delete(s.roles, roleID)
	s.roleEpoch++
	s.roleMu.Unlock()

	// A session carries its role's status and key, which the change may have moved
	s.mu.Lock()
	for userID, c := range s.sessions {
		if c.session.RoleID.Valid && c.session.RoleID.Int32 == roleID {
			delete(s.sessions, userID)
		}
	}
	s.epoch++
	s.mu.Unlock()
}

// InvalidateAllRoles forgets every role's cached grants.
func (s *Service) InvalidateAllRoles() {
	s.roleMu.Lock()
	clear(s.roles)
	s.roleEpoch++
	s.roleMu.Unlock()
}

// ForgetSession drops an account's cached session, for a change made to the
// account in the database (its role, say) that already revoked its tokens.
func (s *Service) ForgetSession(userID int64) {
	s.dropSession(userID)
}

// permissionsOf is what the account's role grants, for a login or profile
// response: never nil, and empty when the role grants nothing (or is gone).
func (s *Service) permissionsOf(ctx context.Context, institutionID, roleID int32) ([]string, error) {
	perms, err := s.RolePermissions(ctx, institutionID, roleID)
	if errors.Is(err, ErrSessionRevoked) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load permissions: %w", err)
	}
	return perms.Slice(), nil
}

// loadRoleFrom reads a role with its grants through q.
func loadRoleFrom(q *db.Queries) func(ctx context.Context, roleID, institutionID int32) (db.GetRoleWithPermissionsByIDRow, error) {
	return func(ctx context.Context, roleID, institutionID int32) (db.GetRoleWithPermissionsByIDRow, error) {
		return q.GetRoleWithPermissionsByID(ctx, db.GetRoleWithPermissionsByIDParams{ID: roleID, InstitutionID: institutionID})
	}
}
