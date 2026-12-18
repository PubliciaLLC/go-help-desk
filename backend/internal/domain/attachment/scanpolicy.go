package attachment

// ScanPolicy decides what an Unavailable verdict means for an upload.
type ScanPolicy string

const (
	// ScanPolicyOff does not scan at all. Honest about it: the admin UI says so,
	// rather than an operator inferring it from an unset variable.
	ScanPolicyOff ScanPolicy = "off"

	// ScanPolicyRequired refuses what it cannot scan. The default wherever a
	// scanner address is configured, because configuring a scanner and then
	// accepting unscanned files is not a position anyone holds deliberately.
	ScanPolicyRequired ScanPolicy = "required"

	// ScanPolicyPermissive accepts what it cannot scan — the old behaviour, named
	// so that choosing it is a choice rather than a default nobody saw.
	ScanPolicyPermissive ScanPolicy = "permissive"
)

// ValidScanPolicy reports whether s names a policy, so a settings write can be
// refused rather than silently falling back.
func ValidScanPolicy(s string) bool {
	switch ScanPolicy(s) {
	case ScanPolicyOff, ScanPolicyRequired, ScanPolicyPermissive:
		return true
	}
	return false
}
