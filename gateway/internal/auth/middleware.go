package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/nexus-social/pkg/grpcutil"
)

type ctxKey string

const userCtxKey ctxKey = "gateway_auth_user"

// Identity represents the authenticated caller extracted from Envoy headers or a JWT.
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

// Verifier resolves caller Identity either from Envoy-verified headers or local JWT verification.
type Verifier struct {
	secret            []byte
	issuer            string
	trustEnvoyHeaders bool
}

// NewVerifier constructs a Verifier. When trustEnvoyHeaders is true, Envoy handles JWT
// cryptographic validation at the edge and forwards verified claims via x-jwt-payload / x-user-*.
func NewVerifier(secret, issuer string, trustEnvoyHeaders bool) *Verifier {
	return &Verifier{
		secret:            []byte(secret),
		issuer:            issuer,
		trustEnvoyHeaders: trustEnvoyHeaders,
	}
}

// Verify parses and validates an access token string locally (used when running without Envoy).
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

// Middleware extracts verified identity (from Envoy headers when enabled, or local JWT fallback),
// attaches Identity to context, and injects x-user-id / x-roles outgoing gRPC metadata.
func (v *Verifier) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var id *Identity
		if v.trustEnvoyHeaders {
			id = identityFromEnvoyHeaders(r)
		} else if token := extractToken(r); token != "" {
			if parsed, err := v.Verify(token); err == nil {
				id = parsed
			}
		}

		if id != nil && id.UserID != "" {
			ctx := context.WithValue(r.Context(), userCtxKey, id)
			ctx = grpcutil.InjectOutgoingUserContext(ctx, id.UserID, id.Roles)
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}

// IdentityFromContext returns the authenticated Identity if present.
func IdentityFromContext(ctx context.Context) (*Identity, bool) {
	id, ok := ctx.Value(userCtxKey).(*Identity)
	return id, ok && id != nil
}

func identityFromEnvoyHeaders(r *http.Request) *Identity {
	if encoded := strings.TrimSpace(r.Header.Get("X-Jwt-Payload")); encoded != "" {
		raw, err := decodeBase64URL(encoded)
		if err == nil {
			var c claims
			if err := json.Unmarshal(raw, &c); err == nil && c.UserID != "" {
				return &Identity{
					UserID:   c.UserID,
					Email:    c.Email,
					Username: c.Username,
					Roles:    c.Roles,
				}
			}
		}
	}

	if uid := strings.TrimSpace(r.Header.Get("X-User-Id")); uid != "" {
		var roles []string
		if rawRoles := strings.TrimSpace(r.Header.Get("X-User-Roles")); rawRoles != "" {
			for _, part := range strings.Split(rawRoles, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					roles = append(roles, trimmed)
				}
			}
		}
		return &Identity{
			UserID:   uid,
			Email:    strings.TrimSpace(r.Header.Get("X-User-Email")),
			Username: strings.TrimSpace(r.Header.Get("X-User-Username")),
			Roles:    roles,
		}
	}
	return nil
}

func decodeBase64URL(s string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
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
