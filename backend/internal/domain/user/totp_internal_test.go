package user

import (
	"testing"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
)

// matchTOTPStep reports the step a code matched (S-21), in the window
// totp.Validate allows: now, then one either side. The table pins each step,
// the window's edges, and that it agrees with the library on every input.
func TestMatchTOTPStep(t *testing.T) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "t", AccountName: "a@test.local"})
	require.NoError(t, err)
	secret := key.Secret()
	now := time.Unix(1_900_000_000, 0)
	n := now.Unix() / 30
	codeFor := func(step int64) string {
		c, err := totp.GenerateCode(secret, time.Unix(step*30, 0))
		require.NoError(t, err)
		return c
	}

	cases := []struct {
		name     string
		code     string
		wantStep int64
		wantOK   bool
	}{
		{name: "the current step", code: codeFor(n), wantStep: n, wantOK: true},
		{name: "the next step", code: codeFor(n + 1), wantStep: n + 1, wantOK: true},
		{name: "the previous step", code: codeFor(n - 1), wantStep: n - 1, wantOK: true},
		{name: "two steps ahead", code: codeFor(n + 2), wantOK: false},
		{name: "two steps back", code: codeFor(n - 2), wantOK: false},
		{name: "too short", code: "12345", wantOK: false},
		{name: "empty", code: "", wantOK: false},
		{name: "not digits", code: "abcdef", wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			step, ok := matchTOTPStep(tc.code, secret, now)
			require.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				require.Equal(t, tc.wantStep, step)
			}
			require.Equal(t, libraryValid(tc.code, secret, now), ok, "agrees with the library")
		})
	}

	t.Run("padding with spaces behaves as the library does", func(t *testing.T) {
		padded := " " + codeFor(n) + " "
		step, ok := matchTOTPStep(padded, secret, now)
		require.Equal(t, libraryValid(padded, secret, now), ok)
		if ok {
			require.Equal(t, n, step)
		}
	})
}

// libraryValid is what totp.Validate answers at now: true only when the
// library finds the code and reports no error. A passcode of the wrong length
// is an error to ValidateCustom, which totp.Validate reads as false.
func libraryValid(code, secret string, now time.Time) bool {
	ok, err := totp.ValidateCustom(code, secret, now, totp.ValidateOpts{
		Period: 30, Skew: 1, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	return err == nil && ok
}
