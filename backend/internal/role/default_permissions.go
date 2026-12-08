package role

import "github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"

// DefaultPermissions is the permission catalog as the permissions table holds
// it. It is rbac.Catalog, the one list the API enforces, so the two never drift.
var DefaultPermissions = func() []Permission {
	out := make([]Permission, len(rbac.Catalog))
	for i, d := range rbac.Catalog {
		out[i] = Permission{ID: string(d.ID), Name: d.Name, Description: d.Description, Category: d.Category}
	}
	return out
}()
