package connection

import (
	"errors"
	"testing"
)

// TestParseAllowListKeepsLegacyHosts: an allow-list stored before the hostname
// refusals must still read, so a host that ParseRedirect now refuses is kept in
// the list and still admitted.
func TestParseAllowListKeepsLegacyHosts(t *testing.T) {
	for _, raw := range []string{`["https://a.-b.example/cb"]`, `["https://1.2.3.4.5/cb"]`} {
		al, err := ParseAllowList([]byte(raw), true)
		if err != nil {
			t.Fatalf("ParseAllowList(%s): %v", raw, err)
		}
		r, err := ParseStoredRedirect(raw[2:len(raw)-2], "")
		if err != nil || !al.Admits(r) {
			t.Errorf("stored redirect %s not admitted: %v", raw, err)
		}
	}
}

// TestParseAllowListRefusesLeadingHyphen: a host that starts with "-" is not a
// host, as beta has always refused it, for a bare entry and for a redirect.
func TestParseAllowListRefusesLeadingHyphen(t *testing.T) {
	for _, raw := range []string{`["-a.example"]`, `["https://-a.example/"]`} {
		if _, err := ParseAllowList([]byte(raw), true); !errors.Is(err, ErrAllowListUnreadable) {
			t.Errorf("ParseAllowList(%s) err = %v, want ErrAllowListUnreadable", raw, err)
		}
	}
}
