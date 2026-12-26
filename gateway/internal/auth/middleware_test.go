package auth

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nexus-social/pkg/grpcutil"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
)

func TestMiddlewareTrustsEnvoyJWTPayloadHeader(t *testing.T) {
	payload, err := json.Marshal(map[string]any{
		"uid":      "user-123",
		"email":    "ada@nexus.dev",
		"username": "ada_lovelace",
		"roles":    []string{"USER", "ADMIN"},
	})
	require.NoError(t, err)
	encoded := base64.RawURLEncoding.EncodeToString(payload)

	v := NewVerifier("", "nexus-auth", true)

	var gotID *Identity
	var gotMD metadata.MD
	h := v.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID, _ = IdentityFromContext(r.Context())
		gotMD, _ = metadata.FromOutgoingContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/query", nil)
	req.Header.Set("X-Jwt-Payload", encoded)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, gotID)
	require.Equal(t, "user-123", gotID.UserID)
	require.Equal(t, "ada@nexus.dev", gotID.Email)
	require.Equal(t, "ada_lovelace", gotID.Username)
	require.Equal(t, []string{"USER", "ADMIN"}, gotID.Roles)
	require.Equal(t, []string{"user-123"}, gotMD.Get(grpcutil.HeaderUserID))
	require.Equal(t, []string{"USER,ADMIN"}, gotMD.Get(grpcutil.HeaderRoles))
}
