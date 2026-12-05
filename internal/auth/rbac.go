package auth

import (
	"encoding/json"
	"net/http"

	"github.com/zeshhq/zesh/internal/db/gen"
)

const (
	RoleViewer = "viewer"
	RoleMember = "member"
	RoleAdmin  = "admin"
	RoleOwner  = "owner"
)

// IsValidRole reports whether role is one of the supported RBAC roles.
func IsValidRole(role string) bool {
	return roleRank(role) > 0
}

// HasRole checks whether userRole satisfies the minimum required role level.
func HasRole(userRole, minRole string) bool {
	min := roleRank(minRole)
	if min == 0 {
		return false
	}
	return roleRank(userRole) >= min
}

func roleRank(role string) int {
	switch role {
	case RoleViewer:
		return 1
	case RoleMember:
		return 2
	case RoleAdmin:
		return 3
	case RoleOwner:
		return 4
	default:
		return 0
	}
}

// Middleware authenticates requests via signed session cookies and enforces RBAC roles.
type Middleware struct {
	sessions *SessionManager
	queries  gen.Querier
}

// NewMiddleware constructs an auth Middleware with mandatory session manager and DB querier.
func NewMiddleware(sessions *SessionManager, queries gen.Querier) *Middleware {
	if sessions == nil {
		panic("auth: session manager cannot be nil")
	}
	if queries == nil {
		panic("auth: querier cannot be nil")
	}
	return &Middleware{
		sessions: sessions,
		queries:  queries,
	}
}

// RequireAuth ensures the request carries a valid signed session cookie belonging to an existing user.
func (m *Middleware) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := m.resolveUser(w, r)
		if !ok {
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
	})
}

// RequireRole ensures the authenticated user holds at least minRole.
func (m *Middleware) RequireRole(minRole string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := UserFromContext(r.Context())
			if !ok {
				user, ok = m.resolveUser(w, r)
				if !ok {
					return
				}
				r = r.WithContext(WithUser(r.Context(), user))
			}

			if !HasRole(user.Role, minRole) {
				writeAuthError(w, http.StatusForbidden, "forbidden", "insufficient permissions for this operation")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func (m *Middleware) resolveUser(w http.ResponseWriter, r *http.Request) (gen.User, bool) {
	userID, err := m.sessions.ReadSession(r)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return gen.User{}, false
	}

	user, err := m.queries.GetUserByID(r.Context(), userID)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired session")
		return gen.User{}, false
	}

	return user, true
}

func writeAuthError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}
