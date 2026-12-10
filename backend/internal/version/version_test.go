package version_test

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/version"
)

// TestVersion_MatchesTheLatestTag catches the mistake v1.1.0 shipped with:
// the constant said 1.0.1, nothing overrode it at build time, and every
// deployment reported the wrong version in its footer and at /api/v1/site.
//
// The check is deliberately one-directional. It fails when the newest release
// tag is AHEAD of the constant, which is the tagged-without-bumping case. It
// stays quiet while the constant is ahead of the tags, which is the normal state
// between bumping and tagging.
func TestVersion_MatchesTheLatestTag(t *testing.T) {
	// In CI a missing git or missing tags is a broken checkout, not a reason to
	// skip: the workflows fetch the release tags (see ci.yml), so this must run.
	ci := os.Getenv("CI") == "true"
	out, err := exec.Command("git", "tag", "--list", "v*", "--sort=-v:refname").Output()
	if err != nil {
		if ci {
			t.Fatalf("CI=true and git unavailable: %v", err)
		}
		t.Skip("git unavailable; nothing to compare against")
	}
	latest, ok := latestRelease(strings.Fields(string(out)))
	if !ok {
		if ci {
			t.Fatal("CI=true and no release tags: the checkout did not fetch the tags")
		}
		t.Skip("no release tags yet")
	}
	require.NotEqual(t, "", version.Version)

	if latest != version.Version {
		t.Logf("latest tag %s, constant %s", latest, version.Version)
		require.Truef(t, isNewer(version.Version, latest),
			"version.Version (%s) is behind the newest tag (%s) — bump it, or the release "+
				"reports the wrong version as v1.1.0 did", version.Version, latest)
	}
}

// latestRelease returns the version of the newest release tag in tags, which
// are in the order git lists them (newest first), and whether there is one.
// Only vX.Y.Z tags are releases: a prerelease such as v1.3.0-rc.1 is not
// compared, because isNewer("1.3.0", "1.3.0-rc.1") is false and a correct
// constant would fail against it.
func latestRelease(tags []string) (string, bool) {
	for _, tag := range tags {
		if releaseTag.MatchString(tag) {
			return strings.TrimPrefix(tag, "v"), true
		}
	}
	return "", false
}

var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// TestLatestRelease pins latestRelease. A prerelease tag never decides the version.
func TestLatestRelease(t *testing.T) {
	cases := []struct {
		name string
		tags []string
		want string
		ok   bool
	}{
		{"prerelease sorts before its release", []string{"v1.3.0-rc.1", "v1.3.0", "v1.2.0"}, "1.3.0", true},
		{"a newer prerelease does not decide", []string{"v1.4.0-rc.1", "v1.3.0"}, "1.3.0", true},
		{"only a prerelease", []string{"v1.3.0-rc.1"}, "", false},
		{"no tags", nil, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := latestRelease(tc.tags)
			require.Equal(t, tc.ok, ok)
			require.Equal(t, tc.want, got)
		})
	}
}

// isNewer reports whether a is a later version than b, comparing numerically
// per component so 1.10.0 beats 1.9.0.
func isNewer(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		if as[i] == bs[i] {
			continue
		}
		return atoi(as[i]) > atoi(bs[i])
	}
	return len(as) > len(bs)
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// TestVersion_IsNotAPlaceholder guards the other direction: a release must not
// ship the development default.
func TestVersion_IsNotAPlaceholder(t *testing.T) {
	require.NotContains(t, version.Version, "dev")
	require.NotEqual(t, "0.0.0", version.Version)
}
