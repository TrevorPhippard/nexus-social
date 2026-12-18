package auth

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/nexus-social/pkg/grpcutil"
)

type ctxKey string

const userCtxKey ctxKey = "gateway_auth_user"

// Identity represents the authenticated caller extracted from a JWT.
type Identity struct {
	UserID   string
	Email    string
	Username string
	Roles    []string
}

type claims struct {
	UserID   string   `json:"uid"`
	Email    string   `json:"email"`
	Username string   `json:"username"`
	Roles    []string `json:"roles"`
	jwt.RegisteredClaims
}

// Verifier validates JWT access tokens.
type Verifier struct {
	secret []byte
	issuer string
}

// NewVerifier constructs a Verifier.
func NewVerifier(secret, issuer string) *Verifier {
	return &Verifier{
		secret: []byte(secret),
		issuer: issuer,
	}
}

// Verify parses and validates an access token string.
func (v *Verifier) Verify(tokenStr string) (*Identity, error) {
	parsed, err := jwt.ParseWithClaims(tokenStr, &claims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return v.secret, nil
	}, jwt.WithIssuer(v.issuer), jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil {
		return nil, err
	}
	c, ok := parsed.Claims.(*claims)
	if !ok || !parsed.Valid || c.UserID == "" {
		return nil, fmt.Errorf("invalid token claims")
	}
	return &Identity{
		UserID:   c.UserID,
		Email:    c.Email,
		Username: c.Username,
		Roles:    c.Roles,
	}, nil
}

// Middleware extracts Bearer tokens (or nexus_access_token cookie), attaches Identity to context,
// and injects x-user-id / x-roles outgoing gRPC metadata.
func (v *Verifier) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := extractToken(r)
		if token != "" {
			if id, err := v.Verify(token); err == nil {
				ctx := context.WithValue(r.Context(), userCtxKey, id)
				ctx = grpcutil.InjectOutgoingUserContext(ctx, id.UserID, id.Roles)
				r = r.WithContext(ctx)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// IdentityFromContext returns the authenticated Identity if present.
func IdentityFromContext(ctx context.Context) (*Identity, bool) {
	id, ok := ctx.Value(userCtxKey).(*Identity)
	return id, ok && id != nil
}

func extractToken(r *http.Request) string {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	if cookie, err := r.Cookie("nexus_access_token"); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	return ""
}
