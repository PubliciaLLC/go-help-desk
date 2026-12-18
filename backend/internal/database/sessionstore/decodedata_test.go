package sessionstore_test

import (
	"bytes"
	"encoding/gob"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/sessionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// DecodeData reads the SessionData out of a stored session payload, the same
// bytes the store writes on Save and reads on Get. It is what the account-wide
// session decisions in the user store decode, row by row, under the lock.
func TestDecodeData(t *testing.T) {
	sd := auth.SessionData{
		UserID: uuid.New(), MFAPassed: true, FactorVerified: true, ProvedWith: "totp:0123456789abcdef",
	}
	encode := func(v any) []byte {
		t.Helper()
		var buf bytes.Buffer
		require.NoError(t, gob.NewEncoder(&buf).Encode(v))
		return buf.Bytes()
	}
	cases := []struct {
		name    string
		data    []byte
		want    auth.SessionData
		wantErr bool
	}{
		{name: "a stored payload", data: encode(map[any]any{auth.SessionDataKey: sd}), want: sd},
		{name: "not gob", data: []byte("\x00garbage"), wantErr: true},
		{name: "gob without session data", data: encode(map[any]any{"other": "x"}), wantErr: true},
		{name: "empty", data: nil, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sessionstore.DecodeData(tc.data)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
