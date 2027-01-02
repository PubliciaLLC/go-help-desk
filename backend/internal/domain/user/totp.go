package user

import (
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/hotp"
)

// totpPeriod is the step length pquerna/otp's totp.Validate uses.
const totpPeriod = 30

// matchTOTPStep reports the time step code is valid for, checking now's step
// and one either side in the order totp.Validate does (now, +1, -1), with its
// parameters (six digits, SHA-1). The step is what replay protection records
// (S-21): the library's Validate says only yes or no.
func matchTOTPStep(code, secret string, now time.Time) (int64, bool) {
	step := now.Unix() / totpPeriod
	for _, s := range []int64{step, step + 1, step - 1} {
		ok, err := hotp.ValidateCustom(code, uint64(s), secret,
			hotp.ValidateOpts{Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err != nil {
			return 0, false
		}
		if ok {
			return s, true
		}
	}
	return 0, false
}
