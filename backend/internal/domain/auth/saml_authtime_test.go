package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSAMLAuthTime(t *testing.T) {
	at := time.Unix(1798720019, 0)
	for name, tc := range map[string]struct {
		values []string
		want   time.Time
	}{
		"whole seconds":      {[]string{"1798720019"}, at},
		"padded":             {[]string{"\n 1798720019 "}, at},
		"absent":             {nil, time.Time{}},
		"empty":              {[]string{""}, time.Time{}},
		"not a number":       {[]string{"2026-12-31T12:26:59Z"}, time.Time{}},
		"a fraction":         {[]string{"1798720019.5"}, time.Time{}},
		"too big":            {[]string{"99999999999999999999"}, time.Time{}},
		"two values":         {[]string{"1798720019", "1798720020"}, time.Time{}},
		"the same one twice": {[]string{"1798720019", "1798720019"}, time.Time{}},
	} {
		t.Run(name, func(t *testing.T) {
			attrs := map[string][]string{"other": {"1798720000"}}
			if tc.values != nil {
				attrs["auth_time"] = tc.values
			}
			require.True(t, tc.want.Equal(SAMLAuthTime(attrs, "auth_time")))
		})
	}
}
