package server

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// emailReaders are the only non-test files that may read the environment's
// email settings: the config that loads them, the server's SMTPEnv that hands
// them to the reader, and the startup line. Each entry must still match
// something, so a file that stops reading them is taken off the list.
var emailReaders = map[string]string{
	"internal/config/config.go":      "the loader and the environment-only helpers",
	"internal/server/email_state.go": "SMTPEnv, the one place the server reads the environment",
	"cmd/server/outbox_wiring.go":    "emailStartLine, the startup line",
}

// envEmailRead is a bare SMTP field or an environment-only helper, read anywhere
// in the code. Word-bounded, so an alias (c := s.cfg; c.SMTPHost) cannot hide it.
var envEmailRead = regexp.MustCompile(`\bSMTP(Host|From|Port|User|Password)\b|\.EmailEnabled\(|\.EmailStatus\(`)

// TestEmailOn_OneRule: no handler reads the environment's email settings on its
// own. Every "is email on" asks emailOn; the environment is read only by the
// files on emailReaders.
func TestEmailOn_OneRule(t *testing.T) {
	root := filepath.Join("..", "..")
	matched := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(filepath.Clean(path))
		rel = strings.TrimPrefix(rel, filepath.ToSlash(filepath.Clean(root))+"/")
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for n, line := range strings.Split(string(src), "\n") {
			if !envEmailRead.MatchString(line) {
				continue
			}
			if _, ok := emailReaders[rel]; ok {
				matched[rel] = true
				continue
			}
			t.Errorf("%s:%d reads the environment's email settings (%s); ask s.emailOn instead",
				rel, n+1, strings.TrimSpace(line))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for f, why := range emailReaders {
		if !matched[f] {
			t.Errorf("%s is on the allow-list (%s) but no longer reads the environment: take it off", f, why)
		}
	}
}

// A failed read of the mail state is one WARN line; a request that was
// cancelled writes nothing, since the public site asks on every page load.
func TestLogEmailReadFailure(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	logEmailReadFailure(cancelled, "reading outgoing email failed", errors.New("boom"))
	require.Empty(t, buf.String(), "a cancelled request was logged")

	logEmailReadFailure(context.Background(), "reading outgoing email failed", errors.New("boom"))
	require.Contains(t, buf.String(), "level=WARN")
	require.Contains(t, buf.String(), "reading outgoing email failed")
}
