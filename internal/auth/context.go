package auth

import (
	"context"

	"github.com/zeshhq/zesh/internal/db/gen"
)

type contextKey string

const userContextKey contextKey = "zesh_authenticated_user"

// WithUser attaches the authenticated user to the request context.
func WithUser(ctx context.Context, user gen.User) context.Context {
	return context.WithValue(ctx, userContextKey, user)
}

// UserFromContext extracts the authenticated user from context if present.
func UserFromContext(ctx context.Context) (gen.User, bool) {
	if ctx == nil {
		return gen.User{}, false
	}
	user, ok := ctx.Value(userContextKey).(gen.User)
	return user, ok
}
