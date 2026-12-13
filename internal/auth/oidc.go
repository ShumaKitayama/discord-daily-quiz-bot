package auth

import (
	"context"
	"net/http"
	"strings"

	"google.golang.org/api/idtoken"
)

// TokenValidator validates a Google ID token for an audience.
type TokenValidator func(ctx context.Context, token, audience string) (*idtoken.Payload, error)

// DefaultValidator validates tokens with Google's public keys.
func DefaultValidator(ctx context.Context, token, audience string) (*idtoken.Payload, error) {
	return idtoken.Validate(ctx, token, audience)
}

// OIDCMiddleware authenticates Cloud Scheduler OIDC tokens.
func OIDCMiddleware(audience, expectedEmail string, disableAuth bool, validate TokenValidator, next http.Handler) http.Handler {
	if validate == nil {
		validate = DefaultValidator
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if disableAuth {
			next.ServeHTTP(w, r)
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		token = strings.TrimSpace(token)
		if !ok || token == "" {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		payload, err := validate(r.Context(), token, audience)
		if err != nil || payload == nil {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		email, _ := payload.Claims["email"].(string)
		verified, _ := payload.Claims["email_verified"].(bool)
		if email == "" || email != expectedEmail || !verified {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
