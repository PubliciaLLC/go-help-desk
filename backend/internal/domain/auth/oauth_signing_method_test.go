package auth_test

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// The server issues HS256 and nothing else, so it verifies HS256 and nothing
// else: a token is accepted only under the method its issuer signs with.
func TestVerifyAccessToken_OnlyTheIssuedMethod(t *testing.T) {
	const key = "jwt-secret"
	claims := auth.Claims{
		ClientID: "c1",
		Scopes:   []string{"tickets:read"},
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	sign := func(m jwt.SigningMethod, k any) string {
		s, err := jwt.NewWithClaims(m, claims).SignedString(k)
		require.NoError(t, err)
		return s
	}
	payload, err := json.Marshal(claims)
	require.NoError(t, err)
	byHand := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) +
		"." + base64.RawURLEncoding.EncodeToString(payload) + "."
	issued, err := auth.IssueAccessToken(auth.OAuthClient{ID: uuid.New(), ClientID: "c1"}, []string{"tickets:read"}, key)
	require.NoError(t, err)

	cases := []struct {
		name    string
		token   string
		wantErr bool
	}{
		{name: "issued by IssueAccessToken", token: issued},
		{name: "HS256 with the key", token: sign(jwt.SigningMethodHS256, []byte(key))},
		{name: "HS384 with the key", token: sign(jwt.SigningMethodHS384, []byte(key)), wantErr: true},
		{name: "HS512 with the key", token: sign(jwt.SigningMethodHS512, []byte(key)), wantErr: true},
		{name: "alg none", token: sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType), wantErr: true},
		{name: "alg none by hand", token: byHand, wantErr: true},
		{name: "HS256 with another key", token: sign(jwt.SigningMethodHS256, []byte("not the server's secret")), wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := auth.VerifyAccessToken(tc.token, key)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "c1", got.ClientID)
		})
	}
}
