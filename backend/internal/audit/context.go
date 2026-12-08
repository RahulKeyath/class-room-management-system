package audit

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
)

// RequestInfo is where a request came from, as the audit trail keeps it.
type RequestInfo struct {
	RequestID string
	IPAddress string
	UserAgent string
}

type requestInfoKey struct{}

// WithRequestInfo attaches info to ctx for every event recorded under it.
func WithRequestInfo(ctx context.Context, info RequestInfo) context.Context {
	return context.WithValue(ctx, requestInfoKey{}, info)
}

// RequestInfoFrom returns the request info attached to ctx, or none.
func RequestInfoFrom(ctx context.Context) RequestInfo {
	info, _ := ctx.Value(requestInfoKey{}).(RequestInfo)
	return info
}

// RequestContext attaches every request's id (from chi's RequestID, which must
// run first), client address (clientIP) and user agent to its context, so the
// events recorded while serving it carry them without services passing them on.
func RequestContext(clientIP func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := WithRequestInfo(r.Context(), RequestInfo{
				RequestID: Truncate(middleware.GetReqID(r.Context()), maxRequestID),
				IPAddress: Truncate(clientIP(r), maxIPAddress),
				UserAgent: Truncate(r.UserAgent(), maxUserAgent),
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// enrich completes ev from ctx: the signed-in account as the actor, unless ev
// names one, and the request's id, address and user agent, unless ev has its
// own. Then it fits ev to the table (normalize).
func enrich(ctx context.Context, ev Event) Event {
	if ev.ActorUserID == nil {
		if id, ok := auth.UserIDFromContext(ctx); ok && id > 0 {
			ev.ActorUserID = &id
			if ev.ActorRoleID == nil {
				if roleID, ok := auth.RoleIDFromContext(ctx); ok && roleID > 0 {
					ev.ActorRoleID = &roleID
				}
			}
			if ev.ActorRoleSlug == "" {
				ev.ActorRoleSlug, _ = auth.RoleSlugFromContext(ctx)
			}
		}
	}
	info := RequestInfoFrom(ctx)
	if ev.RequestID == "" {
		ev.RequestID = info.RequestID
	}
	if ev.IPAddress == "" {
		ev.IPAddress = info.IPAddress
	}
	if ev.UserAgent == "" {
		ev.UserAgent = info.UserAgent
	}
	return normalize(ev)
}
