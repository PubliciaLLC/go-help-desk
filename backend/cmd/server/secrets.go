package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/term"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
)

// secretsSubcommands are the operator commands for secrets at rest. They run
// instead of the server, and each is a dry run unless --confirm is given.
var secretsSubcommands = []string{"rotate-secrets", "adopt-secrets-key", "unseal-secrets"}

// previousEnv is the environment variable rotate-secrets reads the old
// SESSION_SECRET from, in its own environment only. The server never reads it,
// and it is never put in .env or in a Compose file.
const previousEnv = "SESSION_SECRET_PREVIOUS"

// oldSecretMin is the shortest old SESSION_SECRET, the same minimum that
// atrest enforces for the new one.
const oldSecretMin = 32

// secretIO is the terminal and the streams a secrets command uses. main passes
// the process's own (processIO); tests pass fakes.
type secretIO struct {
	out, errOut io.Writer
	stdin       io.Reader
	isTerminal  bool
	// readHidden reads one line from the terminal without echo.
	readHidden func() ([]byte, error)
}

// processIO is the secretIO of this process.
func processIO() secretIO {
	fd := int(os.Stdin.Fd())
	return secretIO{
		out:        os.Stdout,
		errOut:     os.Stderr,
		stdin:      os.Stdin,
		isTerminal: term.IsTerminal(fd),
		readHidden: func() ([]byte, error) { return term.ReadPassword(fd) },
	}
}

// usageError is a refusal of how a command was run, not a failure of the work.
// main exits 2 for it, and 1 for anything else.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// secretsCommand runs one secrets command from the command line. The database
// connection is named go-help-desk-cli, which is how the fence tells the command
// from a running server.
//
// SESSION_SECRET is the key the commands work under; it comes from the
// environment and is never a flag. rotate-secrets also needs the old one, which
// it takes from exactly one source (readPrevious).
func secretsCommand(ctx context.Context, name string, args []string, sio secretIO) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(sio.errOut)
	confirm := fs.Bool("confirm", false, "make the change; without it the command only reports what it would do")
	usage := fmt.Sprintf("usage: /app/server %s [--confirm]", name)
	var prevValue, prevFile *string
	if name == "rotate-secrets" {
		usage = "usage: /app/server rotate-secrets [--confirm] [--previous-secret-file PATH]"
		prevValue = fs.String("previous-secret", "", "the old SESSION_SECRET on the command line: visible to other users and in shell history")
		prevFile = fs.String("previous-secret-file", "", "read the old SESSION_SECRET from this file, or - for stdin")
	}
	if err := fs.Parse(args); err != nil {
		return usageError{fmt.Sprintf("%s: %v", usage, err)}
	}
	if fs.NArg() > 0 {
		return usageError{usage}
	}

	var prev []byte
	if name == "rotate-secrets" {
		p := previousInput{flag: *prevValue, file: *prevFile}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "previous-secret":
				p.flagSet = true
			case "previous-secret-file":
				p.fileSet = true
			}
		})
		p.env, p.envSet = os.LookupEnv(previousEnv)
		var err error
		if prev, err = readPrevious(p, sio); err != nil {
			return err
		}
		defer clear(prev)
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	pool, err := database.New(ctx, cfg.DatabaseURL, "go-help-desk-cli")
	if err != nil {
		return fmt.Errorf("connecting to the database: %w", err)
	}
	defer pool.Close()
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	switch name {
	case "rotate-secrets":
		return rotateSecrets(ctx, sqlDB, cfg.SessionSecret, string(prev), *confirm, sio.out)
	case "adopt-secrets-key":
		return adoptSecretsKey(ctx, sqlDB, cfg.SessionSecret, *confirm, sio.out)
	case "unseal-secrets":
		return unsealSecrets(ctx, sqlDB, cfg.SessionSecret, *confirm, sio.out)
	}
	return fmt.Errorf("unknown secrets command %q", name)
}

// previousInput is what the command line and the environment say about the old
// SESSION_SECRET. Each source is a flag or variable that was given.
type previousInput struct {
	flag, file, env          string
	flagSet, fileSet, envSet bool
}

// sources names the sources that were given, as the operator typed them.
func (p previousInput) sources() []string {
	var given []string
	if p.flagSet {
		given = append(given, "--previous-secret")
	}
	if p.fileSet {
		given = append(given, "--previous-secret-file")
	}
	if p.envSet {
		given = append(given, previousEnv)
	}
	return given
}

// readPrevious returns the old SESSION_SECRET from the one source given. With no
// source, and stdin a terminal, it asks at a prompt that does not echo. The
// secret never appears in an error or in the output; only the names of the
// sources do. The caller clears the result.
func readPrevious(p previousInput, sio secretIO) ([]byte, error) {
	given := p.sources()
	if len(given) > 1 {
		return nil, usageError{fmt.Sprintf("give the old SESSION_SECRET from one source only; these were given: %s",
			strings.Join(given, ", "))}
	}
	if len(given) == 0 && !sio.isTerminal {
		return nil, usageError{"no old SESSION_SECRET: run on a terminal to be asked for it, " +
			"or give it with --previous-secret-file or SESSION_SECRET_PREVIOUS"}
	}

	var secret []byte
	var err error
	switch {
	case len(given) == 0:
		fmt.Fprint(sio.errOut, "Old SESSION_SECRET (input hidden): ")
		secret, err = sio.readHidden()
		fmt.Fprintln(sio.errOut)
		if err != nil {
			return nil, fmt.Errorf("reading the old SESSION_SECRET: %w", err)
		}
	case p.flagSet:
		fmt.Fprintln(sio.errOut, "warning: a secret on the command line is visible to other users and in shell history; prefer --previous-secret-file or the prompt")
		secret = []byte(p.flag)
	case p.fileSet:
		if secret, err = readSecretFile(p.file, sio.stdin); err != nil {
			return nil, err
		}
	case p.envSet:
		secret = []byte(p.env)
	}

	secret = trimOneNewline(secret)
	switch {
	case len(secret) == 0:
		clear(secret)
		return nil, errors.New("the old SESSION_SECRET is empty")
	case len(secret) < oldSecretMin:
		clear(secret)
		return nil, fmt.Errorf("the old SESSION_SECRET must be at least %d bytes, like SESSION_SECRET", oldSecretMin)
	}
	return secret, nil
}

// readSecretFile reads the old secret from path, or from stdin when path is "-".
// The error names the path, never the content.
func readSecretFile(path string, stdin io.Reader) ([]byte, error) {
	if path == "-" {
		b, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("reading the old SESSION_SECRET from stdin: %w", err)
		}
		return b, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading --previous-secret-file: %w", err)
	}
	return b, nil
}

// trimOneNewline removes one trailing line ending, LF or CRLF, as a text editor
// or a password manager's copy adds. A second newline is part of the value.
func trimOneNewline(b []byte) []byte {
	if bytes.HasSuffix(b, []byte("\r\n")) {
		return b[:len(b)-2]
	}
	if bytes.HasSuffix(b, []byte("\n")) {
		return b[:len(b)-1]
	}
	return b
}

// rotateSecrets re-seals every stored secret from previous to current.
func rotateSecrets(ctx context.Context, db *sql.DB, current, previous string, confirm bool, out io.Writer) error {
	if previous == "" {
		return errors.New("the old SESSION_SECRET is empty: give it with the prompt, --previous-secret-file or SESSION_SECRET_PREVIOUS")
	}
	if previous == current {
		return errors.New("the old SESSION_SECRET is the same as SESSION_SECRET: give the value the stored secrets were sealed under")
	}
	newKey, err := atrest.DeriveKey(current)
	if err != nil {
		return fmt.Errorf("SESSION_SECRET: %w", err)
	}
	oldKey, err := atrest.DeriveKey(previous)
	if err != nil {
		return fmt.Errorf("the old SESSION_SECRET: %w", err)
	}
	rep, err := atreststore.Rotate(ctx, db, oldKey, newKey, confirm)
	if err != nil {
		return err
	}
	if rep.Current {
		fmt.Fprintln(out, "The stored secrets are already under this SESSION_SECRET: nothing to do.")
		return nil
	}
	if rep.Applied {
		fmt.Fprintf(out, "Rotated %d secrets to this SESSION_SECRET, and sealed %d plaintext secrets.\n", rep.Rotated, rep.Sealed)
	} else {
		fmt.Fprintf(out, "Would rotate %d secrets to this SESSION_SECRET, and seal %d plaintext secrets.\n", rep.Rotated, rep.Sealed)
	}
	printLocations(out, rep.ByLocation)
	printList(out, "Left as they are (they open under neither key):", rep.Unreadable)
	if !rep.Applied {
		fmt.Fprintln(out, "\nNothing was changed. Run again with --confirm to rotate, and give the old SESSION_SECRET the same way.")
		return nil
	}
	fmt.Fprintln(out, "\nNext: nothing to restart. Servers waiting in maintenance mode start by themselves within a few seconds.")
	fmt.Fprintln(out, "Remove the old SESSION_SECRET from wherever you gave it for this run. Do not put it in .env or the service environment.")
	return nil
}

// adoptSecretsKey clears the stored secrets that current cannot open. It is the
// recovery when the old SESSION_SECRET is lost, and it lists what it clears
// before it does anything.
func adoptSecretsKey(ctx context.Context, db *sql.DB, current string, confirm bool, out io.Writer) error {
	key, err := atrest.DeriveKey(current)
	if err != nil {
		return fmt.Errorf("SESSION_SECRET: %w", err)
	}
	rep, err := atreststore.Adopt(ctx, db, key, confirm)
	if err != nil {
		return err
	}
	if len(rep.Discarded) == 0 {
		fmt.Fprintln(out, "No stored secret needs clearing.")
	} else {
		verb := "Would clear"
		if rep.Applied {
			verb = "Cleared"
		}
		printList(out, fmt.Sprintf("%s these stored secrets, which this SESSION_SECRET cannot open:", verb), rep.Discarded)
		fmt.Fprintln(out, "\nWebhooks listed had a signing secret that cannot be read: they are disabled and the secret is cleared.")
		fmt.Fprintln(out, "Give each a new signing secret, then enable it. Enabling one with no secret is allowed, and it then sends unsigned, as a webhook created without a secret does.")
		fmt.Fprintln(out, "TOTP accounts listed must enrol again. Reputation providers whose keys were cleared are off.")
		fmt.Fprintln(out, "SAML and OIDC secrets listed are unset: enter the new values in the admin settings.")
	}
	if !rep.Applied {
		fmt.Fprintln(out, "\nNothing was changed. Run again with --confirm to adopt this SESSION_SECRET.")
		return nil
	}
	fmt.Fprintf(out, "\nAdopted this SESSION_SECRET; sealed %d plaintext secrets.\n", rep.Sealed)
	return nil
}

// unsealSecrets writes every sealed secret back as plaintext. It is the way
// back to a release that does not seal, and it refuses if any value will not open.
func unsealSecrets(ctx context.Context, db *sql.DB, current string, confirm bool, out io.Writer) error {
	key, err := atrest.DeriveKey(current)
	if err != nil {
		return fmt.Errorf("SESSION_SECRET: %w", err)
	}
	rep, err := atreststore.Unseal(ctx, db, key, confirm)
	if err != nil {
		return err
	}
	if !rep.Applied {
		fmt.Fprintf(out, "Would unseal %d stored secrets. Nothing was changed. Run again with --confirm to unseal.\n", rep.Unsealed)
		return nil
	}
	fmt.Fprintf(out, "Unsealed %d stored secrets and removed the secret key check.\n", rep.Unsealed)
	return nil
}

// printLocations writes the count of values per location prefix, in order.
func printLocations(out io.Writer, byLocation map[string]int) {
	keys := make([]string, 0, len(byLocation))
	for k := range byLocation {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(out, "  %s: %d\n", k, byLocation[k])
	}
}

// printList writes a heading and the locations, one per line. A location names
// a row, never a value.
func printList(out io.Writer, heading string, locs []string) {
	if len(locs) == 0 {
		return
	}
	fmt.Fprintf(out, "%s\n", heading)
	for _, l := range locs {
		fmt.Fprintf(out, "  %s\n", l)
	}
}
