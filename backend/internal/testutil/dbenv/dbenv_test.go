package dbenv

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDecide(t *testing.T) {
	cases := []struct {
		name              string
		url, ci, optional string
		want              verdict
	}{
		{"url set, CI unset", "postgres://x", "", "", run},
		{"url set, CI=true", "postgres://x", "true", "", run},
		{"no url, CI unset", "", "", "", skip},
		{"no url, CI=false", "", "false", "", skip},
		{"no url, CI=true", "", "true", "", fail},
		{"no url, CI=true, optional=1", "", "true", "1", skip},
		{"no url, CI=true, optional=0", "", "true", "0", fail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decide(tc.url, tc.ci, tc.optional); got != tc.want {
				t.Fatalf("decide(%q, %q, %q) = %v, want %v", tc.url, tc.ci, tc.optional, got, tc.want)
			}
		})
	}
}

// Only this package reads TEST_DATABASE_URL from the environment; every other test
// goes through URL, so the CI rule holds for all of them.
func TestOnlyDbenvReadsTheDatabaseURL(t *testing.T) {
	re := regexp.MustCompile(`os\.(Getenv|LookupEnv)\("TEST_DATABASE_URL"\)`)
	root := filepath.Join("..", "..", "..")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if filepath.Base(path) == "dbenv" && strings.HasSuffix(filepath.Dir(path), "testutil") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if re.MatchString(line) {
				t.Errorf("%s:%d reads TEST_DATABASE_URL directly; use dbenv.URL(t)", path, i+1)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking backend: %v", err)
	}
}
