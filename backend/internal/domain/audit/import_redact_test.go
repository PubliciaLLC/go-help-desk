package audit

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// roundTrip is what the database does to an entry's JSON: numbers come back as
// float64, and containers stay containers.
func roundTrip(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The CSV import's entries (#876) as the writers store them, read back through
// Redact: the fields an administrator needs are shown, and nothing that could
// be a secret, an address or a name is.
func TestRedact_ImportEntriesShowTheirFieldsAndNoSecret(t *testing.T) {
	accountCreated := roundTrip(t, map[string]any{
		"role": "staff", "auth": "local", "import_id": "0f7a7c2e-1111-4222-8333-944455556666",
	})
	summary := roundTrip(t, map[string]any{
		"import_rows": 3, "import_created": 2, "import_exists": 0, "import_errors": 1, "import_released": 1,
		"import_role_user": 1, "import_role_staff": 1,
		"import_user_ids": "a1b2,c3d4", "credential_mode": "generated", "notify": true,
	})
	cases := []struct {
		name  string
		after map[string]any
		want  map[string]string
	}{
		{
			name:  "user_created from the New user form or an import",
			after: accountCreated,
			want:  map[string]string{"role": "staff", "auth": "local", "import_id": "0f7a7c2e-1111-4222-8333-944455556666"},
		},
		{
			name:  "users_imported summary",
			after: summary,
			want: map[string]string{
				"import_rows": "3", "import_created": "2", "import_exists": "0", "import_errors": "1", "import_released": "1",
				"import_role_user": "1", "import_role_staff": "1",
				"import_user_ids": "a1b2,c3d4", "credential_mode": "generated", "notify": "true",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, got := Redact(nil, tc.after)
			for k, v := range tc.want {
				if fmt.Sprint(got[k]) != v {
					t.Errorf("%s = %v, want %s (shown)", k, got[k], v)
				}
			}
			for k, v := range got {
				if _, ok := tc.want[k]; !ok {
					t.Errorf("unexpected key %s shown as %v", k, v)
				}
				if s := fmt.Sprint(v); strings.Contains(s, "@") {
					t.Errorf("%s carries an address: %s", k, s)
				}
			}
		})
	}
}

// A mode named password_mode is hidden, which is why the summary says
// credential_mode: a name with "password" in it would read as a secret.
func TestRedact_PasswordModeIsAPlaceholder(t *testing.T) {
	_, got := Redact(nil, roundTrip(t, map[string]any{"password_mode": "generate"}))
	if got["password_mode"] != redactedPlaceholder {
		t.Fatalf("password_mode = %v, want the placeholder", got["password_mode"])
	}
}
