package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/term"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
)

// oldSecretInput builds the input and the streams a rotate-secrets run sees.
// tty says whether stdin is a terminal; hidden is what the prompt reads.
func oldSecretInput(stdin string, tty bool, hidden string) (secretIO, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	return secretIO{
		out:        &out,
		errOut:     &errOut,
		stdin:      strings.NewReader(stdin),
		isTerminal: tty,
		readHidden: func() ([]byte, error) { return []byte(hidden), nil },
	}, &out, &errOut
}

// unsetEnv removes key for the test and restores it at cleanup.
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	prev, had := os.LookupEnv(key)
	require.NoError(t, os.Unsetenv(key))
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, prev)
		}
	})
}

// The old secret comes from exactly one source. A file or stdin drops one
// trailing newline; the flag and the environment variable are taken as they are.
func TestReadPrevious_Sources(t *testing.T) {
	const old = "0123456789abcdef0123456789abcdef-old-secret"
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
		return p
	}
	cases := []struct {
		name      string
		in        previousInput
		stdin     string
		tty       bool
		hidden    string
		hiddenErr bool
		hiddenEOF bool
		want      string
		warn      string // on errOut
		noWarn    bool   // errOut must not mention a warning
		usage     bool   // refused with a usageError (exit 2)
		wantErr   string
		value     string // a value that must never show in an error
	}{
		{
			name: "plain flag warns and is used", in: previousInput{flag: old, flagSet: true},
			want: old, warn: "a secret on the command line is visible to other users and in shell history; prefer --previous-secret-file or the prompt",
		},
		{
			name: "file with one trailing newline", in: previousInput{file: write("nl", old+"\n"), fileSet: true},
			want: old, noWarn: true,
		},
		{
			name: "file with CRLF", in: previousInput{file: write("crlf", old+"\r\n"), fileSet: true},
			want: old, noWarn: true,
		},
		{
			name: "file with no newline", in: previousInput{file: write("bare", old), fileSet: true},
			want: old, noWarn: true,
		},
		{
			name: "file keeps all but one trailing newline", in: previousInput{file: write("two", old+"\n\n"), fileSet: true},
			want: old + "\n", noWarn: true,
		},
		{
			name: "dash reads stdin", in: previousInput{file: "-", fileSet: true}, stdin: old + "\n",
			want: old, noWarn: true,
		},
		{
			name: "env", in: previousInput{env: old, envSet: true},
			want: old, noWarn: true,
		},
		{
			name: "env keeps a trailing newline: it is part of the value", in: previousInput{env: old + "\n", envSet: true},
			want: old + "\n", noWarn: true,
		},
		{
			name: "flag keeps a trailing newline", in: previousInput{flag: old + "\n", flagSet: true},
			want: old + "\n", warn: "visible to other users",
		},
		{
			name: "prompt on a terminal when nothing else is given", in: previousInput{},
			tty: true, hidden: old, want: old, noWarn: true,
		},
		{
			name: "prompt read fails", in: previousInput{}, tty: true, hiddenErr: true,
			wantErr: "reading the old SESSION_SECRET",
		},
		{
			name: "nothing given and no terminal", in: previousInput{}, usage: true,
			wantErr: "no old SESSION_SECRET",
		},
		{
			name: "flag and file are refused and named", usage: true,
			in:      previousInput{flag: old, flagSet: true, file: write("f1", old), fileSet: true},
			wantErr: "--previous-secret, --previous-secret-file", value: old,
		},
		{
			name: "flag and env are refused and named", usage: true,
			in:      previousInput{flag: old, flagSet: true, env: old, envSet: true},
			wantErr: "--previous-secret, SESSION_SECRET_PREVIOUS", value: old,
		},
		{
			name: "file and env are refused and named", usage: true, tty: true,
			in:      previousInput{file: write("f2", old), fileSet: true, env: old, envSet: true},
			wantErr: "--previous-secret-file, SESSION_SECRET_PREVIOUS", value: old,
		},
		{
			name: "all three are refused", usage: true,
			in:      previousInput{flag: old, flagSet: true, file: write("f3", old), fileSet: true, env: old, envSet: true},
			wantErr: "--previous-secret, --previous-secret-file, SESSION_SECRET_PREVIOUS", value: old,
		},
		{
			name: "empty flag", in: previousInput{flag: "", flagSet: true},
			wantErr: "from --previous-secret is empty",
		},
		{
			name: "empty env (set by hand; the wiring treats it as unset)", in: previousInput{env: "", envSet: true},
			wantErr: "from SESSION_SECRET_PREVIOUS is empty",
		},
		{
			name: "empty file", in: previousInput{file: write("empty", "\n"), fileSet: true},
			wantErr: "from --previous-secret-file is empty",
		},
		{
			name: "empty stdin", in: previousInput{file: "-", fileSet: true},
			wantErr: "from --previous-secret-file - is empty",
		},
		{
			name: "short by one byte", in: previousInput{env: old[:31], envSet: true},
			wantErr: "at least 32 bytes", value: old[:31],
		},
		{
			name: "short file with CRLF is still short", in: previousInput{file: write("short", old[:31]+"\r\n"), fileSet: true},
			wantErr: "at least 32 bytes", value: old[:31],
		},
		{
			name: "missing file names the flag and the path, not a value", in: previousInput{file: filepath.Join(dir, "missing"), fileSet: true},
			wantErr: "--previous-secret-file",
		},
		{
			name: "a directory is not a secret file", in: previousInput{file: dir, fileSet: true},
			wantErr: "--previous-secret-file",
		},
		{
			name: "dash on a terminal is refused before anything is read", in: previousInput{file: "-", fileSet: true},
			tty: true, usage: true, wantErr: "stdin is a terminal",
		},
		{
			name: "a prompt that reads end of file is no secret", in: previousInput{}, tty: true, hiddenEOF: true,
			wantErr: "no old SESSION_SECRET entered",
		},
		{
			name: "an empty prompt is no secret", in: previousInput{}, tty: true,
			wantErr: "no old SESSION_SECRET entered",
		},
		{
			name: "a file over 4096 bytes is refused and names no value", in: previousInput{file: write("big", strings.Repeat("a", 4097)), fileSet: true},
			wantErr: "longer than 4096 bytes",
		},
		{
			name: "stdin over 4096 bytes is refused", in: previousInput{file: "-", fileSet: true}, stdin: strings.Repeat("a", 4097),
			wantErr: "longer than 4096 bytes",
		},
		{
			name: "exactly 4096 bytes on disk is read", in: previousInput{file: write("edge", strings.Repeat("a", 4095)+"\n"), fileSet: true},
			want: strings.Repeat("a", 4095), noWarn: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sio, _, errOut := oldSecretInput(tc.stdin, tc.tty, tc.hidden)
			if tc.hiddenEOF {
				sio.readHidden = func() ([]byte, error) { return nil, io.EOF }
			}
			if tc.hiddenErr {
				sio.readHidden = func() ([]byte, error) { return nil, errors.New("no terminal") }
			}
			got, err := readOld(tc.in, sio)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, tc.wantErr)
				if tc.value != "" {
					require.NotContains(t, err.Error(), tc.value, "an error never carries the secret")
				}
				require.Equal(t, tc.usage, isUsage(err), "exit 2 only for how the command was run")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
			if tc.warn != "" {
				require.Contains(t, errOut.String(), tc.warn)
			}
			if tc.noWarn {
				require.NotContains(t, errOut.String(), "visible to other users")
			}
		})
	}
}

// The prompt is written to stderr and the answer never is.
func TestReadPrevious_PromptWritesNoEcho(t *testing.T) {
	const old = "0123456789abcdef0123456789abcdef-old-secret"
	sio, out, errOut := oldSecretInput("", true, old)
	got, err := readOld(previousInput{}, sio)
	require.NoError(t, err)
	require.Equal(t, old, string(got))
	require.Contains(t, errOut.String(), "Old SESSION_SECRET (input hidden): ")
	require.Empty(t, out.String())
	require.NotContains(t, errOut.String(), old)
}

// isUsage reports whether err is a refusal of how the command was run.
func isUsage(err error) bool {
	var ue usageError
	return errors.As(err, &ue)
}

// Two sources, or none without a terminal, exit 2 from secretsCommand. Neither
// touches the database, so these need no Postgres.
func TestSecretsCommand_RefusalsAreUsageErrors(t *testing.T) {
	const old = "0123456789abcdef0123456789abcdef-old-secret"
	cases := []struct {
		name  string
		args  []string
		tty   bool
		usage bool
	}{
		{name: "two sources", args: []string{"--previous-secret", old, "--previous-secret-file", "x"}, usage: true},
		{name: "no source without a terminal", args: []string{}, usage: true},
		{name: "unknown flag", args: []string{"--nope"}, usage: true},
		{name: "positional argument", args: []string{"extra"}, usage: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			unsetEnv(t, "SESSION_SECRET_PREVIOUS")
			sio, _, _ := oldSecretInput("", tc.tty, "")
			err := secretsCommand(context.Background(), "rotate-secrets", tc.args, sio)
			require.Error(t, err)
			require.Equal(t, tc.usage, isUsage(err))
			require.NotContains(t, err.Error(), old)
		})
	}
	t.Run("the flag is not defined on other commands", func(t *testing.T) {
		err := secretsCommand(context.Background(), "adopt-secrets-key", []string{"--previous-secret", "x"}, secretIO{})
		require.True(t, isUsage(err))
	})
}

// The old secret is the same as the new one: refused, without either value.
func TestRotateSecrets_RefusesOldSameAsCurrent(t *testing.T) {
	db, closeDB := newRotateDB(t)
	defer closeDB()
	var out bytes.Buffer
	err := rotateSecrets(context.Background(), db, cliNewSecret, cliNewSecret, true, &out)
	require.ErrorContains(t, err, "same as SESSION_SECRET")
	require.NotContains(t, err.Error(), cliNewSecret)
}

// The text after a confirmed rotation says what happens next, and does not send
// the operator to restart replicas or to edit the environment.
func TestRotateSecrets_NextStepDescribesMaintenance(t *testing.T) {
	db, closeDB := newRotateDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, err := atrest.DeriveKey(cliOldSecret)
	require.NoError(t, err)
	_, err = atreststore.Open(ctx, db, oldKey)
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, rotateSecrets(ctx, db, cliNewSecret, cliOldSecret, true, &out))
	text := out.String()
	require.Contains(t, text, "servers waiting in maintenance mode start by themselves within a few seconds; start any server that is not running.")
	require.Contains(t, text, "Do not put it in .env")
	require.NotContains(t, text, "start the replicas")
	require.NotContains(t, text, "remove SESSION_SECRET_PREVIOUS")
}

// A wrong old secret on a dry run changes nothing and says so.
func TestRotateSecrets_DryRunPointsAtConfirm(t *testing.T) {
	db, closeDB := newRotateDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, err := atrest.DeriveKey(cliOldSecret)
	require.NoError(t, err)
	_, err = atreststore.Open(ctx, db, oldKey)
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, rotateSecrets(ctx, db, cliNewSecret, cliOldSecret, false, &out))
	require.Contains(t, out.String(), "Nothing was changed. Run again with --confirm")
	require.NotContains(t, out.String(), cliOldSecret)
	_, err = atreststore.Open(ctx, db, oldKey)
	require.NoError(t, err, "the dry run left the stored secrets under the old key")
}

// newRotateDB is an isolated database that a test can open the stored secrets in.
func newRotateDB(t *testing.T) (*sql.DB, func()) {
	t.Helper()
	dsn := startDSN(t)
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	return db, func() { _ = db.Close() }
}

// seedRotation stores a setting under oldSecret, the way a server does before a
// rotation, and returns the DSN of the database it is in.
func seedRotation(t *testing.T, oldSecret string) string {
	t.Helper()
	dsn := startDSN(t)
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	defer db.Close()
	ctx := context.Background()
	_, err = db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('oidc_client_secret', '"client-secret"'::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`)
	require.NoError(t, err)
	_, err = atreststore.Open(ctx, db, gateKey(t, oldSecret))
	require.NoError(t, err)
	return dsn
}

// setCLIEnv points the command at dsn with the new secret, and clears the old
// secret's environment variable so each case names its own source.
func setCLIEnv(t *testing.T, dsn string) {
	t.Helper()
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("BASE_URL", "http://localhost")
	t.Setenv("SESSION_SECRET", cliNewSecret)
	unsetEnv(t, "SESSION_SECRET_PREVIOUS")
}

// Each source runs the whole command: the stored secret moves to the new key, and
// the server's start under the new key reads it.
func TestSecretsCommand_RotatesFromEachSource(t *testing.T) {
	cases := []struct {
		name  string
		args  func(t *testing.T) []string
		env   string // SESSION_SECRET_PREVIOUS, when set
		stdin string
		tty   bool
	}{
		{name: "file", args: func(t *testing.T) []string {
			p := filepath.Join(t.TempDir(), "old")
			require.NoError(t, os.WriteFile(p, []byte(cliOldSecret+"\n"), 0o600))
			return []string{"--previous-secret-file", p, "--confirm"}
		}},
		{name: "file from stdin", args: func(*testing.T) []string {
			return []string{"--previous-secret-file", "-", "--confirm"}
		}, stdin: cliOldSecret + "\n"},
		{name: "env", args: func(*testing.T) []string { return []string{"--confirm"} }, env: cliOldSecret},
		{name: "prompt", args: func(*testing.T) []string { return []string{"--confirm"} }, tty: true},
		{name: "flag", args: func(*testing.T) []string {
			return []string{"--previous-secret", cliOldSecret, "--confirm"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := seedRotation(t, cliOldSecret)
			setCLIEnv(t, dsn)
			if tc.env != "" {
				t.Setenv("SESSION_SECRET_PREVIOUS", tc.env)
			}
			sio, out, errOut := oldSecretInput(tc.stdin, tc.tty, cliOldSecret)
			require.NoError(t, secretsCommand(context.Background(), "rotate-secrets", tc.args(t), sio))
			require.Contains(t, out.String(), "Rotated 1 secrets")
			require.NotContains(t, out.String()+errOut.String(), cliOldSecret)

			db, err := sql.Open("pgx", dsn)
			require.NoError(t, err)
			defer db.Close()
			rep, err := atreststore.Open(context.Background(), db, gateKey(t, cliNewSecret))
			require.NoError(t, err, "the start under the new secret reads the rotated value")
			require.Empty(t, rep.Unreadable)
		})
	}
}

// A dry run asks for the old secret, from any source, and changes nothing. Its
// output never shows the secret, the mutant that echoes it before the "Nothing
// was changed" line included.
func TestSecretsCommand_DryRunChangesNothing(t *testing.T) {
	noArgs := func(*testing.T) []string { return nil }
	cases := []struct {
		name  string
		args  func(t *testing.T) []string
		env   string
		stdin string
		tty   bool
	}{
		{name: "prompt", args: noArgs, tty: true},
		{name: "file", args: func(t *testing.T) []string {
			p := filepath.Join(t.TempDir(), "old")
			require.NoError(t, os.WriteFile(p, []byte(cliOldSecret+"\n"), 0o600))
			return []string{"--previous-secret-file", p}
		}},
		{name: "stdin", args: func(*testing.T) []string { return []string{"--previous-secret-file", "-"} }, stdin: cliOldSecret + "\n"},
		{name: "env", args: noArgs, env: cliOldSecret},
		{name: "flag", args: func(*testing.T) []string { return []string{"--previous-secret", cliOldSecret} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := seedRotation(t, cliOldSecret)
			setCLIEnv(t, dsn)
			if tc.env != "" {
				t.Setenv(previousEnv, tc.env)
			}
			sio, out, errOut := oldSecretInput(tc.stdin, tc.tty, cliOldSecret)
			require.NoError(t, secretsCommand(context.Background(), "rotate-secrets", tc.args(t), sio))
			require.Contains(t, out.String(), "Nothing was changed. Run again with --confirm")
			require.NotContains(t, out.String(), cliOldSecret)
			require.NotContains(t, out.String(), cliNewSecret, "a dry run never prints SESSION_SECRET either")
			require.NotContains(t, errOut.String(), cliOldSecret)
			require.NotContains(t, errOut.String(), cliNewSecret)

			db, err := sql.Open("pgx", dsn)
			require.NoError(t, err)
			defer db.Close()
			_, err = atreststore.Open(context.Background(), db, gateKey(t, cliOldSecret))
			require.NoError(t, err, "still under the old secret")
		})
	}
}

// A wrong old secret changes nothing, exits 1 (not a usage error), and its
// message names no secret and no key id.
func TestSecretsCommand_WrongOldSecretChangesNothing(t *testing.T) {
	const wrong = "wrong-old-secret-0123456789abcdef0123456789-do-not-print"
	dsn := seedRotation(t, cliOldSecret)
	setCLIEnv(t, dsn)
	p := filepath.Join(t.TempDir(), "wrong")
	require.NoError(t, os.WriteFile(p, []byte(wrong+"\n"), 0o600))
	sio, out, errOut := oldSecretInput("", false, "")
	err := secretsCommand(context.Background(), "rotate-secrets", []string{"--previous-secret-file", p, "--confirm"}, sio)
	require.Error(t, err)
	require.False(t, isUsage(err))
	require.NotContains(t, err.Error(), wrong)
	require.NotContains(t, err.Error(), cliOldSecret)
	require.NotContains(t, err.Error(), cliNewSecret)
	for _, secret := range []string{cliOldSecret, cliNewSecret} {
		require.NotContains(t, err.Error(), gateKey(t, secret).ID(), "no key id either")
	}
	require.NotContains(t, out.String()+errOut.String(), wrong)

	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	defer db.Close()
	_, err = atreststore.Open(context.Background(), db, gateKey(t, cliOldSecret))
	require.NoError(t, err, "the rotation changed nothing")
}

// The old secret never appears on stdout, stderr, in the audit entry, or in an
// error, on the success path or the refusal path. The marker is unique enough
// that finding it anywhere is a leak.
func TestSecretsCommand_OldSecretIsNeverWritten(t *testing.T) {
	const marker = "marker-old-secret-7d41c9e0b2f84a6a9c0e1d2f3a4b5c6d-never-printed"
	dsn := seedRotation(t, marker)
	setCLIEnv(t, dsn)
	sio, out, errOut := oldSecretInput("", false, "")
	err := secretsCommand(context.Background(), "rotate-secrets",
		[]string{"--previous-secret", marker, "--confirm"}, sio)
	require.NoError(t, err)
	require.Contains(t, errOut.String(), "visible to other users", "the flag warns")
	require.NotContains(t, out.String(), marker)
	require.NotContains(t, errOut.String(), marker)

	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	defer db.Close()
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM audit_log
		WHERE action = 'secrets_rotated' AND (before::text LIKE '%' || $1 || '%' OR after::text LIKE '%' || $1 || '%')`,
		marker).Scan(&n))
	require.Zero(t, n, "the audit entry never carries the secret")
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'secrets_rotated'`).Scan(&n))
	require.Equal(t, 1, n, "and the rotation was audited")
}

// readOld is the whole life of one source: choose it, then read it.
func readOld(p previousInput, sio secretIO) ([]byte, error) {
	src, err := resolvePrevious(p, sio.isTerminal)
	if err != nil {
		return nil, err
	}
	old, err := readPrevious(src, p, sio)
	return old.value, err
}

// countPrompts makes sio's prompt count its calls, and returns the counter.
func countPrompts(sio *secretIO) *int {
	n := new(int)
	read := sio.readHidden
	sio.readHidden = func() ([]byte, error) {
		*n++
		return read()
	}
	return n
}

// connectAs holds one connection to dsn under application name appName, as a
// running server does, until the returned func is called.
func connectAs(t *testing.T, dsn, appName string) func() {
	t.Helper()
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("application_name", appName)
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	require.NoError(t, err)
	_, err = db.Exec("SELECT 1")
	require.NoError(t, err)
	return func() { _ = db.Close() }
}

// A file readable by others is still read, with a warning that names the file
// and never the secret. A file readable by its owner only gets no warning.
func TestReadPrevious_FileModeWarns(t *testing.T) {
	const old = "0123456789abcdef0123456789abcdef-old-secret"
	for _, mode := range []os.FileMode{0o600, 0o640, 0o644} {
		t.Run(fmt.Sprintf("%o", mode), func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "old")
			require.NoError(t, os.WriteFile(p, []byte(old+"\n"), 0o600))
			require.NoError(t, os.Chmod(p, mode))
			sio, _, errOut := oldSecretInput("", false, "")
			got, err := readOld(previousInput{file: p, fileSet: true}, sio)
			require.NoError(t, err)
			require.Equal(t, old, string(got))
			if mode == 0o600 {
				require.NotContains(t, errOut.String(), "readable by other users")
				return
			}
			require.Contains(t, errOut.String(), "readable by other users")
			require.Contains(t, errOut.String(), p)
			require.NotContains(t, errOut.String(), old)
		})
	}
}

// SESSION_SECRET_PREVIOUS set but empty is unset: a leftover `SESSION_SECRET_PREVIOUS=`
// line in a sourced env file must not count as a source.
func TestPreviousFromEnv_EmptyIsUnset(t *testing.T) {
	const old = "0123456789abcdef0123456789abcdef-old-secret"
	t.Setenv(previousEnv, "")
	v, set := previousFromEnv(os.LookupEnv)
	require.False(t, set)
	require.Empty(t, v)

	t.Setenv(previousEnv, old)
	v, set = previousFromEnv(os.LookupEnv)
	require.True(t, set)
	require.Equal(t, old, v)

	unsetEnv(t, previousEnv)
	_, set = previousFromEnv(os.LookupEnv)
	require.False(t, set)
}

// An empty SESSION_SECRET_PREVIOUS on a terminal still gets the prompt.
func TestSecretsCommand_EmptyEnvGetsThePrompt(t *testing.T) {
	dsn := seedRotation(t, cliOldSecret)
	setCLIEnv(t, dsn)
	t.Setenv(previousEnv, "")
	sio, out, _ := oldSecretInput("", true, cliOldSecret)
	asked := countPrompts(&sio)
	require.NoError(t, secretsCommand(context.Background(), "rotate-secrets", []string{"--confirm"}, sio))
	require.Equal(t, 1, *asked, "the prompt is the source")
	require.Contains(t, out.String(), "Rotated 1 secrets")
}

// An empty SESSION_SECRET_PREVIOUS without a terminal is no source at all.
func TestSecretsCommand_EmptyEnvWithoutTerminalIsNoSource(t *testing.T) {
	t.Setenv(previousEnv, "")
	sio, _, _ := oldSecretInput("", false, "")
	err := secretsCommand(context.Background(), "rotate-secrets", nil, sio)
	require.True(t, isUsage(err))
	require.ErrorContains(t, err, "no old SESSION_SECRET")
}

// The environment is a source when a terminal is present, and the prompt is not
// asked: the env source wins over the default.
func TestSecretsCommand_EnvWinsOverTerminalWithoutPrompting(t *testing.T) {
	dsn := seedRotation(t, cliOldSecret)
	setCLIEnv(t, dsn)
	t.Setenv(previousEnv, cliOldSecret)
	sio, out, _ := oldSecretInput("", true, cliOldSecret)
	asked := countPrompts(&sio)
	require.NoError(t, secretsCommand(context.Background(), "rotate-secrets", []string{"--confirm"}, sio))
	require.Zero(t, *asked)
	require.Contains(t, out.String(), "Rotated 1 secrets")
}

// The environment and a flag are two sources, and two sources are refused on a
// terminal too, before any prompt.
func TestSecretsCommand_EnvAndFlagWithTerminalRefused(t *testing.T) {
	t.Setenv(previousEnv, cliOldSecret)
	sio, _, _ := oldSecretInput("", true, cliOldSecret)
	asked := countPrompts(&sio)
	err := secretsCommand(context.Background(), "rotate-secrets", []string{"--previous-secret", cliOldSecret}, sio)
	require.True(t, isUsage(err))
	require.ErrorContains(t, err, "SESSION_SECRET_PREVIOUS")
	require.Zero(t, *asked)
}

// The old secret is not asked for until the configuration loads: a typed secret
// must not be followed by "DATABASE_URL is required".
func TestSecretsCommand_NoPromptBeforeConfig(t *testing.T) {
	t.Setenv("SESSION_SECRET", cliNewSecret)
	t.Setenv("BASE_URL", "http://localhost")
	unsetEnv(t, "DATABASE_URL")
	unsetEnv(t, previousEnv)
	sio, _, _ := oldSecretInput("", true, cliOldSecret)
	asked := countPrompts(&sio)
	err := secretsCommand(context.Background(), "rotate-secrets", []string{"--confirm"}, sio)
	require.Error(t, err)
	require.False(t, isUsage(err))
	require.ErrorContains(t, err, "loading config")
	require.Zero(t, *asked)
}

// A running server is refused before the secret is asked for, so the operator
// does not type the secret to be told a server is still connected.
func TestSecretsCommand_NoPromptWhileAServerIsConnected(t *testing.T) {
	dsn := seedRotation(t, cliOldSecret)
	setCLIEnv(t, dsn)
	release := connectAs(t, dsn, atreststore.ServerAppName)
	defer release()
	sio, _, _ := oldSecretInput("", true, cliOldSecret)
	asked := countPrompts(&sio)
	err := secretsCommand(context.Background(), "rotate-secrets", []string{"--confirm"}, sio)
	require.ErrorIs(t, err, atreststore.ErrServerConnected)
	require.Zero(t, *asked)
}

// The exit status of a failed secrets command: 2 for a usage refusal, 1 otherwise.
func TestSecretsExitCode(t *testing.T) {
	require.Equal(t, 2, secretsExitCode(usageError{"x"}))
	require.Equal(t, 2, secretsExitCode(fmt.Errorf("wrapped: %w", usageError{"x"})))
	require.Equal(t, 1, secretsExitCode(errors.New("boom")))
	require.Equal(t, 1, secretsExitCode(fmt.Errorf("loading: %w", atreststore.ErrNeitherKey)))
}

// processIO wires the real terminal and streams: the check that decides
// whether the prompt is offered is the real one.
func TestProcessIO_WiresTheRealStreams(t *testing.T) {
	sio := processIO()
	require.Equal(t, os.Stdin, sio.stdin)
	require.Equal(t, os.Stdout, sio.out)
	require.Equal(t, os.Stderr, sio.errOut)
	require.Equal(t, term.IsTerminal(int(os.Stdin.Fd())), sio.isTerminal)
	require.NotNil(t, sio.readHidden)
}

// A prompt that reads end of file, or an empty line, is not a secret and does not hang.
func TestReadPrevious_PromptEOFIsAnError(t *testing.T) {
	sio, _, _ := oldSecretInput("", true, "")
	sio.readHidden = func() ([]byte, error) { return nil, io.EOF }
	_, err := readOld(previousInput{}, sio)
	require.ErrorContains(t, err, "no old SESSION_SECRET entered")
}

// A key that legitimately ends in a newline is given verbatim by the
// environment; a file's line ending is not part of the key, so the same key in a
// file is refused with a hint that names the newline.
func TestSecretsCommand_TrailingNewlineInTheKey(t *testing.T) {
	keyNL := cliOldSecret + "\n"
	dsn := seedRotation(t, keyNL)
	setCLIEnv(t, dsn)
	t.Setenv(previousEnv, keyNL)
	sio, out, _ := oldSecretInput("", false, "")
	require.NoError(t, secretsCommand(context.Background(), "rotate-secrets", []string{"--confirm"}, sio))
	require.Contains(t, out.String(), "Rotated 1 secrets")

	dsn = seedRotation(t, keyNL)
	setCLIEnv(t, dsn)
	p := filepath.Join(t.TempDir(), "old")
	require.NoError(t, os.WriteFile(p, []byte(keyNL), 0o600))
	sio, _, _ = oldSecretInput("", false, "")
	err := secretsCommand(context.Background(), "rotate-secrets", []string{"--previous-secret-file", p, "--confirm"}, sio)
	require.ErrorIs(t, err, atreststore.ErrNeitherKey)
	require.ErrorContains(t, err, "trailing newline was removed")
	require.ErrorContains(t, err, "--previous-secret")
	require.NotContains(t, err.Error(), keyNL)
}

// A rerun after a committed rotation answers nothing to do, with or without a
// running server, and asks for no secret.
func TestSecretsCommand_RerunWhenAlreadyRotated(t *testing.T) {
	dsn := seedRotation(t, cliOldSecret)
	setCLIEnv(t, dsn)
	sio, _, _ := oldSecretInput("", true, cliOldSecret)
	require.NoError(t, secretsCommand(context.Background(), "rotate-secrets", []string{"--confirm"}, sio))

	for _, running := range []bool{false, true} {
		t.Run(fmt.Sprintf("server running %v", running), func(t *testing.T) {
			if running {
				release := connectAs(t, dsn, atreststore.ServerAppName)
				defer release()
			}
			sio, out, _ := oldSecretInput("", true, cliOldSecret)
			asked := countPrompts(&sio)
			require.NoError(t, secretsCommand(context.Background(), "rotate-secrets", []string{"--confirm"}, sio))
			require.Zero(t, *asked, "no secret is asked for")
			require.Contains(t, out.String(), "nothing to do: every secret is already sealed under this SESSION_SECRET")
			require.Contains(t, out.String(), "SESSION_SECRET key id: "+gateKey(t, cliNewSecret).ID())
		})
	}
}

// blockingTerminal is a terminal that gives no input until release is closed,
// then reports end of file.
type blockingTerminal struct{ release chan struct{} }

func (b blockingTerminal) Read([]byte) (int, error) {
	<-b.release
	return 0, io.EOF
}

// terminalLog records the calls the hidden prompt makes on the terminal, in order.
type terminalLog struct {
	mu     sync.Mutex
	events []string
}

func (l *terminalLog) add(e string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

func (l *terminalLog) got() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.events...)
}

// makeRaw records the raw switch and returns the restore that belongs to it.
func (l *terminalLog) makeRaw() (func() error, error) {
	l.add("raw")
	return func() error {
		l.add("restore")
		return nil
	}, nil
}

// loggingTerminal reads a line, recording each read in the log.
type loggingTerminal struct {
	log  *terminalLog
	data *strings.Reader
}

func (t loggingTerminal) Read(p []byte) (int, error) {
	t.log.add("read")
	return t.data.Read(p)
}

// The terminal is made raw before the reader starts, and the one state made is
// restored once, after the read, in that order.
func TestReadHiddenLine_RawBeforeReadAndRestoredOnce(t *testing.T) {
	log := &terminalLog{}
	ops := terminalOps{
		in:      loggingTerminal{log: log, data: strings.NewReader(cliOldSecret + "\n")},
		makeRaw: log.makeRaw,
	}
	got, err := readHiddenLine(ops, make(chan os.Signal, 1))
	require.NoError(t, err)
	require.Equal(t, cliOldSecret, string(got))
	ev := log.got()
	require.Equal(t, "raw", ev[0], "the terminal is made raw before the first read")
	require.Equal(t, "restore", ev[len(ev)-1], "and restored after the last")
	for _, e := range ev[1 : len(ev)-1] {
		require.Equal(t, "read", e)
	}
}

// A signal that arrives while the prompt waits abandons the read and restores the
// state made, once. makeRaw is never called after the restore, whatever the
// signal: the terminal is never left without echo.
func TestReadHiddenLine_SignalRestoresOnceAndNeverMakesRawAfter(t *testing.T) {
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(signalName(sig), func(t *testing.T) {
			release := make(chan struct{})
			defer close(release)
			log := &terminalLog{}
			ops := terminalOps{
				in:      blockingTerminal{release: release},
				makeRaw: log.makeRaw,
			}
			sigs := make(chan os.Signal, 1)
			sigs <- sig
			got, err := readHiddenLine(ops, sigs)
			var ie interruptError
			require.ErrorAs(t, err, &ie)
			require.Equal(t, sig, ie.sig)
			require.Nil(t, got)
			require.Equal(t, []string{"raw", "restore"}, log.got(),
				"the terminal is made raw once, before the read, and restored once: nothing is made raw after the restore")
			require.Contains(t, err.Error(), signalName(sig))
			require.NotContains(t, err.Error(), cliOldSecret)
		})
	}
}

// A control byte other than the ones readRawLine handles refuses the line, and the
// error names no part of what was typed.
func TestReadRawLine_Keys(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
		err   error
		intr  bool
		bad   string // an error that must be errControlByte
	}{
		{name: "ctrl-d at the start is end of file", input: "\x04", err: io.EOF},
		{name: "ctrl-d with no more input is end of file", input: "", err: io.EOF},
		{name: "ctrl-c is an interrupt", input: "abc\x03", intr: true},
		{name: "backspace edits the line", input: "abc\x7fd\r", want: "abd"},
		{name: "ctrl-u clears the line", input: "abc\x15de\r", want: "de"},
		{name: "ctrl-d after text ends the line", input: "ab\x04", want: "ab"},
		{name: "carriage return ends the line", input: "xy\r\n", want: "xy"},
		{name: "a tab is refused", input: "ab\tc\r", bad: "ab"},
		{name: "an escape from an arrow key is refused", input: "ab\x1b[A\r", bad: "ab"},
		{name: "a control byte after text is refused", input: "hunter2\x01\r", bad: "hunter2"},
		{name: "ctrl-d after a control byte is refused", input: "ab\tc\x04", bad: "ab"},
		{name: "ctrl-c after a control byte is still an interrupt", input: "ab\tc\x03", intr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readRawLine(strings.NewReader(tc.input))
			switch {
			case tc.intr:
				var ie interruptError
				require.ErrorAs(t, err, &ie)
				require.Equal(t, os.Interrupt, ie.sig)
			case tc.bad != "":
				require.ErrorIs(t, err, errControlByte)
				require.Contains(t, err.Error(), "type or paste the secret again")
				require.Nil(t, got)
				require.NotContains(t, err.Error(), tc.bad)
			case tc.err != nil:
				require.ErrorIs(t, err, tc.err)
			default:
				require.NoError(t, err)
				require.Equal(t, tc.want, string(got))
			}
		})
	}
}

// The rest of a bad line is read and discarded up to its end, and input after that
// line is left for the next read: the caller's terminal restore discards it.
func TestReadRawLine_BadLineIsReadToItsEnd(t *testing.T) {
	r := strings.NewReader("ab\tcd\x7fef\x1b[A\rsecond line\r")
	got, err := readRawLine(r)
	require.ErrorIs(t, err, errControlByte)
	require.Nil(t, got)
	rest, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, "second line\r", string(rest), "the bad line ends at its CR; the next line is not read here")
}

// Every exit restores the terminal once, after the read, including a read that
// ends at end of file.
func TestReadHiddenLine_RestoresOnEndOfFile(t *testing.T) {
	log := &terminalLog{}
	ops := terminalOps{in: strings.NewReader(""), makeRaw: log.makeRaw}
	_, err := readHiddenLine(ops, make(chan os.Signal, 1))
	require.ErrorIs(t, err, io.EOF)
	require.Equal(t, []string{"raw", "restore"}, log.got())
}

// A file that is a terminal (for example /dev/stdin) is refused before it is read,
// as a usage error; the refusal names no value.
func TestReadSecretFile_RefusesATerminal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old")
	require.NoError(t, os.WriteFile(path, []byte(cliOldSecret+"\n"), 0o600))
	prev := fileIsTerminal
	fileIsTerminal = func(*os.File) bool { return true }
	t.Cleanup(func() { fileIsTerminal = prev })
	var errOut bytes.Buffer
	got, err := readSecretFile(path, &errOut)
	require.True(t, isUsage(err), "a terminal is a usage refusal, exit 2")
	require.ErrorContains(t, err, "names a terminal")
	require.Nil(t, got)
	require.NotContains(t, err.Error(), cliOldSecret)
	require.NotContains(t, errOut.String(), cliOldSecret)
}

// With no check row there is nothing to rotate from: refused before the old secret
// is asked for, on a terminal or not.
func TestSecretsCommand_NoCheckRowRefusesBeforeThePrompt(t *testing.T) {
	dsn := startDSN(t)
	setCLIEnv(t, dsn)
	sio, _, _ := oldSecretInput("", true, "")
	sio.readHidden = func() ([]byte, error) {
		t.Error("the old secret was asked for with no check row")
		return nil, nil
	}
	err := secretsCommand(context.Background(), "rotate-secrets", nil, sio)
	require.ErrorIs(t, err, atreststore.ErrNoCheck)
}

// The exit status of an interrupted run is 128 plus the signal, as a shell reports it.
func TestSecretsExitCode_InterruptsAreTheShellStatus(t *testing.T) {
	require.Equal(t, 130, secretsExitCode(interruptError{sig: syscall.SIGINT}))
	require.Equal(t, 143, secretsExitCode(interruptError{sig: syscall.SIGTERM}))
	require.Equal(t, 130, secretsExitCode(fmt.Errorf("reading: %w", interruptError{sig: os.Interrupt})))
}

// The real process exits 2 for a usage refusal and 1 for a failure, with the
// environment cleared: the re-exec pattern of args_test.go.
func TestMainSecretsExitCodes(t *testing.T) {
	if args := os.Getenv("GHD_TEST_SECRETS_ARGS"); args != "" {
		os.Args = append([]string{"server"}, strings.Fields(args)...)
		main()
		return // not reached: main exits
	}
	cases := map[string]struct {
		args string
		code int
		want string
	}{
		"two sources":                  {"rotate-secrets --previous-secret x --previous-secret-file y", 2, "one source only"},
		"no source without a terminal": {"rotate-secrets", 2, "no old SESSION_SECRET"},
		"a failure that is not usage":  {"rotate-secrets --previous-secret-file /nonexistent/old-secret", 1, "loading config"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestMainSecretsExitCodes$")
			cmd.Env = []string{"GHD_TEST_SECRETS_ARGS=" + tc.args}
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			require.ErrorAs(t, err, &exit, "output: %s", out)
			require.Equal(t, tc.code, exit.ExitCode(), "output: %s", out)
			require.Contains(t, string(out), tc.want)
		})
	}
}

// adopt-secrets-key and unseal-secrets never read SESSION_SECRET_PREVIOUS.
func TestSecretsCommand_OtherCommandsIgnorePreviousSecret(t *testing.T) {
	const marker = "marker-env-previous-never-read-0123456789abcdef-zz"
	for _, name := range []string{"adopt-secrets-key", "unseal-secrets"} {
		t.Run(name, func(t *testing.T) {
			dsn := seedRotation(t, cliOldSecret)
			setCLIEnv(t, dsn)
			t.Setenv(previousEnv, marker)
			sio, out, errOut := oldSecretInput("", false, "")
			err := secretsCommand(context.Background(), name, nil, sio)
			// A dry run: unseal refuses the values sealed under the other key,
			// adopt lists them. Neither reads the old secret.
			if err != nil {
				require.False(t, isUsage(err))
				require.NotContains(t, err.Error(), marker)
			}
			require.NotContains(t, out.String()+errOut.String(), marker)
		})
	}
}

// A positional argument, or a flag with a value, is refused without
// echoing what was typed, and the flag package writes nothing of its own.
func TestSecretsCommand_UsageNeverEchoesWhatWasTyped(t *testing.T) {
	const marker = "marker-typed-on-command-line-0123456789abcdef-zz"
	cases := map[string][]string{
		"positional secret":       {marker},
		"confirm with a value":    {"--confirm=" + marker},
		"unknown flag with value": {"--" + marker + "=1"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			sio, out, errOut := oldSecretInput("", true, "")
			err := secretsCommand(context.Background(), "rotate-secrets", args, sio)
			require.True(t, isUsage(err))
			require.NotContains(t, err.Error(), marker)
			require.NotContains(t, out.String()+errOut.String(), marker)
		})
	}
}

// The usage line names the real binary's command form and all four sources.
func TestSecretsCommand_UsageNamesTheSources(t *testing.T) {
	sio, _, _ := oldSecretInput("", true, "")
	err := secretsCommand(context.Background(), "rotate-secrets", []string{"extra"}, sio)
	require.ErrorContains(t, err, "server rotate-secrets")
	for _, want := range []string{"--previous-secret-file", "--previous-secret", "SESSION_SECRET_PREVIOUS", "prompt"} {
		require.ErrorContains(t, err, want)
	}
}
