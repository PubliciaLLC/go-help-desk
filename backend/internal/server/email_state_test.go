package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEmailOn_OneRule: no handler reads the environment's email switch or the
// SMTP fields on its own. Every "is email on" asks emailOn, and the environment
// is read in one place, SMTPEnv.
func TestEmailOn_OneRule(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	banned := []string{".EmailEnabled(", ".EmailStatus(", "cfg.SMTP", "s.cfg.SMTP"}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "email_state.go" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for n, line := range strings.Split(string(src), "\n") {
			for _, b := range banned {
				if strings.Contains(line, b) {
					t.Errorf("%s:%d reads the environment directly (%s); ask s.emailOn instead", f, n+1, b)
				}
			}
		}
	}
}
