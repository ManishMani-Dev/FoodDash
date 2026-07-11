package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/ManishMani-Dev/FoodDash/pkg/auth"
	"github.com/ManishMani-Dev/FoodDash/pkg/httpx"
)

type ctxKey string

const claimsKey ctxKey = "claims"

// Authenticator verifies the Bearer JWT and stashes the claims in the request
// context. Routes wrapped with this require a valid token.
type Authenticator struct {
	tokens *auth.Manager
}

func NewAuthenticator(tokens *auth.Manager) *Authenticator {
	return &Authenticator{tokens: tokens}
}

func (a *Authenticator) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || token == "" {
			httpx.Error(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		claims, err := a.tokens.Verify(token)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		ctx := context.WithValue(r.Context(), claimsKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireRole enforces RBAC: the caller's role must be in the allowed set.
// Stack it AFTER RequireAuth. Example:
//
//	r.With(auth.RequireAuth, auth.RequireRole(RoleCustomer)).Post("/orders", h.PlaceOrder)
func (a *Authenticator) RequireRole(roles ...auth.Role) func(http.Handler) http.Handler {
	allowed := make(map[auth.Role]struct{}, len(roles))
	for _, r := range roles {
		allowed[r] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := ClaimsFrom(r.Context())
			if claims == nil {
				httpx.Error(w, http.StatusUnauthorized, "not authenticated")
				return
			}
			if _, ok := allowed[claims.Role]; !ok {
				httpx.Error(w, http.StatusForbidden, "insufficient role")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ClaimsFrom extracts JWT claims placed by RequireAuth.
func ClaimsFrom(ctx context.Context) *auth.Claims {
	c, _ := ctx.Value(claimsKey).(*auth.Claims)
	return c
}
