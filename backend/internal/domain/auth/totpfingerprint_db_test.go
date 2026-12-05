package auth_test

import (
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The Go fingerprint and the expression GetSession computes in SQL must agree
// byte for byte, or a session minted from one would never match the other and
// every TOTP session would be restricted at load.
func TestTOTPFingerprint_MatchesSQL(t *testing.T) {
	db, cleanup := testutil.NewIsolatedDB(t)
	defer cleanup()

	secrets := []string{
		"JBSWY3DPEHPK3PXP",
		"",
		"ünïcödé secret",
		"a-much-longer-base32-looking-secret-ABCDEFGHIJKLMNOPQRSTUVWXYZ234567",
	}
	for _, secret := range secrets {
		t.Run(secret, func(t *testing.T) {
			var got string
			err := db.SQL.QueryRow(
				`SELECT left(encode(sha256(convert_to($1::text,'UTF8')),'hex'),16)`, secret,
			).Scan(&got)
			if err != nil {
				t.Fatalf("sql fingerprint: %v", err)
			}
			if want := auth.TOTPFingerprint(secret); got != want {
				t.Errorf("TOTPFingerprint(%q) = %q, SQL gives %q", secret, want, got)
			}
		})
	}
}
