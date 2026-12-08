// Package account keeps an account's login in step with the profile it signs
// in for (a staff member's employment, a student's enrolment): an account
// whose profile has left the institution cannot sign in, and its tokens stop
// working at once.
package account

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// Login statuses this package moves accounts between. An account in any other
// status (suspended by an operator, say) is left alone: a profile edit never
// lifts a suspension.
const (
	Active   = "active"
	Inactive = "inactive"
)

var (
	// ErrLastRoleAdmin is returned when deactivating the account would leave
	// the institution without an active account that can manage roles.
	ErrLastRoleAdmin = errors.New("this would leave your institution without anyone who can manage roles")
	// ErrNotFound is returned when the account is missing or of another institution.
	ErrNotFound = errors.New("account not found")
)

// Change is what moving an account's login to a status would do.
type Change struct {
	Account db.GetUserByIDRow
	// Status is where the login would move; Changes says whether it moves at all
	Status  string
	Changes bool
}

// Plan reads the account and works out what moving its login to status would
// do: nothing when it is there already, or in a status this package does not
// manage, or (unless reactivate) when it would be reactivated.
func Plan(ctx context.Context, q *db.Queries, institutionID int32, userID int64, status string, reactivate bool) (Change, error) {
	acct, err := q.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Change{}, ErrNotFound
	}
	if err != nil {
		return Change{}, fmt.Errorf("failed to fetch account: %w", err)
	}
	if !acct.InstitutionID.Valid || acct.InstitutionID.Int32 != institutionID {
		return Change{}, ErrNotFound
	}
	return Change{Account: acct, Status: status, Changes: moves(acct.Status, status, reactivate)}, nil
}

// moves reports whether a login in status current moves to target: only
// between the statuses this package manages, never to where it already is,
// and back to active only when reactivating.
func moves(current, target string, reactivate bool) bool {
	managed := current == Active || current == Inactive
	return managed && current != target && (target != Active || reactivate)
}

// Apply makes the change within q's transaction. Deactivating revokes every
// token issued to the account (unless tokensRevoked says that is done
// already) and may not leave the institution without an active account that
// can manage roles: it takes the institution's access-control lock (as role
// changes do) and refuses with ErrLastRoleAdmin. Callers must drop the
// account's cached session once the transaction commits, whichever way the
// login moved: a session cached while the account was inactive would refuse
// it for a while after it is reactivated.
func Apply(ctx context.Context, q *db.Queries, institutionID int32, c Change, tokensRevoked bool) error {
	if !c.Changes {
		return nil
	}
	deactivating := c.Status != Active
	var before int64
	if deactivating {
		if err := q.LockInstitutionAccessControl(ctx, institutionID); err != nil {
			return fmt.Errorf("failed to lock roles: %w", err)
		}
		var err error
		if before, err = q.CountActiveRoleAdmins(ctx, institutionID); err != nil {
			return fmt.Errorf("failed to count role administrators: %w", err)
		}
	}
	n, err := q.SetUserStatus(ctx, db.SetUserStatusParams{
		ID:            c.Account.ID,
		InstitutionID: institutionID,
		Status:        c.Status,
		Revoke:        deactivating && !tokensRevoked,
	})
	if err != nil {
		return fmt.Errorf("failed to update login status: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if deactivating {
		after, err := q.CountActiveRoleAdmins(ctx, institutionID)
		if err != nil {
			return fmt.Errorf("failed to count role administrators: %w", err)
		}
		if before > 0 && after == 0 {
			return ErrLastRoleAdmin
		}
	}
	return nil
}
