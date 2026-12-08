package httpx

import (
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
)

// CORS answers browsers from the allowed origins only. With allowLocalhost
// (development) any http(s)://localhost or 127.0.0.1 origin is allowed too.
// The API authenticates with bearer tokens, never cookies, so credentials are
// not allowed.
func CORS(allowed []string, allowLocalhost bool) func(http.Handler) http.Handler {
	isAllowed := func(origin string) bool {
		if slices.Contains(allowed, origin) {
			return true
		}
		if !allowLocalhost {
			return false
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return false
		}
		host := u.Hostname()
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			w.Header().Add("Vary", "Origin")
			if origin != "" && isAllowed(origin) {
				h := w.Header()
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Platform-Admin-Secret")
				h.Set("Access-Control-Expose-Headers", "Retry-After, X-Request-Id, Content-Disposition, X-Export-Count, X-Export-Truncated")
				h.Set("Access-Control-Max-Age", "600")
			}
			// Preflights end here; without the headers above the browser refuses the call
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders sets the headers every API response carries. The API only
// serves JSON, so nothing in it may be framed, sniffed or run as a page. HSTS
// is only sent in production, where the API is served over TLS.
func SecurityHeaders(hsts bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("Cross-Origin-Resource-Policy", "same-site")
			if hsts {
				h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ClientIP returns the address a request came from. Behind a trusted proxy
// that is the last X-Forwarded-For entry (the one the proxy itself added;
// anything before it is whatever the client claimed).
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			entries := strings.Split(xff[len(xff)-1], ",")
			if ip := strings.TrimSpace(entries[len(entries)-1]); net.ParseIP(ip) != nil {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// RequestLogger logs one structured line per request: its id, method, path,
// status, size, duration and, once authenticated, the account and
// institution. Bodies, query strings and headers are never logged, so no
// password, token or personal detail is either. Health checks log at debug.
func RequestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ctx, identity := auth.WithIdentitySlot(r.Context())
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r.WithContext(ctx))

			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			level := slog.LevelInfo
			switch {
			case r.URL.Path == "/health" || r.URL.Path == "/ready":
				level = slog.LevelDebug
			case status >= 500:
				level = slog.LevelError
			case status >= 400:
				level = slog.LevelWarn
			}
			attrs := []slog.Attr{
				slog.String("request_id", middleware.GetReqID(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", status),
				slog.Int("bytes", ww.BytesWritten()),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
			}
			if identity.UserID != 0 {
				attrs = append(attrs,
					slog.Int64("user_id", identity.UserID),
					slog.Int("institution_id", int(identity.InstitutionID)))
			}
			logger.LogAttrs(r.Context(), level, "request", attrs...)
		})
	}
}

// RetryAfter sets the Retry-After header, in whole seconds, rounding up.
func RetryAfter(w http.ResponseWriter, wait time.Duration) {
	seconds := int((wait + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
}
