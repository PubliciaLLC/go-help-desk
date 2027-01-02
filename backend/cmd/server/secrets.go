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
	"os/signal"
	"sort"
	"strings"
	"syscall"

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

// usageError is a refusal of how a command was run, not a failure of the work.
// main exits 2 for it, and 1 for anything else.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// secretsExitCode is the exit status of a failed secrets command: 2 for a usage
// refusal (how the command was run), 128 plus the signal for an interrupt, as a
// shell reports it, and 1 for anything else.
func secretsExitCode(err error) int {
	var ie interruptError
	if errors.As(err, &ie) {
		if s, ok := ie.sig.(syscall.Signal); ok {
			return 128 + int(s)
		}
		return 130
	}
	var ue usageError
	if errors.As(err, &ue) {
		return 2
	}
	return 1
}

// secretsCommand runs one secrets command from the command line. The database
// connection is named go-help-desk-cli, which is how the fence tells the command
// from a running server.
//
// SESSION_SECRET is the key the commands work under; it comes from the
// environment and is never a flag. rotate-secrets also needs the old one. The
// command line is checked for its source first, then the configuration loads and
// the database opens. A rotation that already committed answers nothing to do,
// without asking for anything. Otherwise the fence is checked, and only then is
// the old secret read: an operator is never asked for a secret the command
// cannot use.
func secretsCommand(ctx context.Context, name string, args []string, sio secretIO) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	// The flag package would echo a bad value (--confirm=VALUE). Nothing it
	// writes goes out; the usage error below says what was wrong, not the value.
	fs.SetOutput(io.Discard)
	confirm := fs.Bool("confirm", false, "make the change; without it the command only reports what it would do")
	usage := fmt.Sprintf("usage: server %s [--confirm]", name)
	var prevValue, prevFile *string
	if name == "rotate-secrets" {
		usage = "usage: server rotate-secrets [--confirm] [--previous-secret-file PATH | --previous-secret VALUE]; " +
			"the old SESSION_SECRET comes from one of: the prompt on a terminal, --previous-secret-file, " +
			"--previous-secret, or SESSION_SECRET_PREVIOUS in the environment"
		prevValue = fs.String("previous-secret", "", "the old SESSION_SECRET on the command line: visible to other users and in shell history")
		prevFile = fs.String("previous-secret-file", "", "read the old SESSION_SECRET from this file, or - for stdin")
	}
	if err := fs.Parse(args); err != nil {
		return usageError{usage + " (a flag was not valid)"}
	}
	if fs.NArg() > 0 {
		return usageError{usage}
	}

	var p previousInput
	var src string
	if name == "rotate-secrets" {
		p = previousInput{flag: *prevValue, file: *prevFile}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "previous-secret":
				p.flagSet = true
			case "previous-secret-file":
				p.fileSet = true
			}
		})
		p.env, p.envSet = previousFromEnv(os.LookupEnv)
		var err error
		if src, err = resolvePrevious(p, sio.isTerminal); err != nil {
			return err
		}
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
		newKey, err := atrest.DeriveKey(cfg.SessionSecret)
		if err != nil {
			return fmt.Errorf("SESSION_SECRET: %w", err)
		}
		// A read only: a committed rotation makes a rerun a no-op, so it needs no
		// secret, and it answers even while a server runs (nothing is written).
		id, ok, err := atreststore.CheckRowKeyID(ctx, sqlDB)
		if err != nil {
			return err
		}
		if ok && id == newKey.ID() {
			fmt.Fprintln(sio.out, "nothing to do: every secret is already sealed under this SESSION_SECRET.")
			fmt.Fprintf(sio.out, "SESSION_SECRET key id: %s\n", newKey.ID())
			return nil
		}
		// Nothing to rotate from: refused before anyone is asked for a secret.
		if !ok {
			return atreststore.ErrNoCheck
		}
		// The unseal marker names no key, so there is nothing to rotate from:
		// refused before anyone is asked for the old secret.
		if id == "" {
			return atreststore.ErrUnsealed
		}
		if err := atreststore.CheckFence(ctx, sqlDB); err != nil {
			return err
		}
		old, err := readPrevious(src, p, sio)
		if err != nil {
			return err
		}
		defer clear(old.value)
		err = rotateSecrets(ctx, sqlDB, cfg.SessionSecret, string(old.value), *confirm, sio.out)
		if errors.Is(err, atreststore.ErrNeitherKey) && old.stripped {
			return fmt.Errorf("%w. A trailing newline was removed from the old SESSION_SECRET read from %s: "+
				"if the secret itself ends in a newline, give it with --previous-secret or SESSION_SECRET_PREVIOUS, "+
				"which take the value as it is", err, old.src)
		}
		return err
	case "adopt-secrets-key":
		return adoptSecretsKey(ctx, sqlDB, cfg.SessionSecret, *confirm, sio.out)
	case "unseal-secrets":
		return unsealSecrets(ctx, sqlDB, cfg.SessionSecret, *confirm, sio.out)
	}
	return fmt.Errorf("unknown secrets command %q", name)
}

// The names of the four sources as the operator types them. srcPrompt is what the
// command does when no source is given on a terminal.
const (
	srcPrompt = "the prompt"
	srcFlag   = "--previous-secret"
	srcFile   = "--previous-secret-file"
	srcStdin  = "--previous-secret-file -"
	srcEnv    = previousEnv
)

// maxOldSecretRead bounds a read of the old secret from a file or stdin. A secret
// is at least 32 bytes; anything this long is the wrong file.
const maxOldSecretRead = 4 << 10

// previousFromEnv reads SESSION_SECRET_PREVIOUS through lookup. Set but empty is
// unset: an env file left with the line `SESSION_SECRET_PREVIOUS=` must not count
// as a source, or take the prompt's place.
func previousFromEnv(lookup func(string) (string, bool)) (string, bool) {
	v, ok := lookup(previousEnv)
	return v, ok && v != ""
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
		given = append(given, srcFlag)
	}
	if p.fileSet {
		given = append(given, srcFile)
	}
	if p.envSet {
		given = append(given, srcEnv)
	}
	return given
}

// resolvePrevious chooses the one source the old secret comes from, or refuses
// the command line: none without a terminal, more than one source, or a dash on a
// terminal, which would echo the typed secret on screen. It reads nothing; the
// caller reads the source once the command has passed its other checks.
func resolvePrevious(p previousInput, isTerminal bool) (string, error) {
	given := p.sources()
	switch {
	case len(given) > 1:
		return "", usageError{fmt.Sprintf("give the old SESSION_SECRET from one source only; these were given: %s",
			strings.Join(given, ", "))}
	case len(given) == 0 && !isTerminal:
		return "", usageError{"no old SESSION_SECRET: run on a terminal to be asked for it, " +
			"or give it with --previous-secret-file (- reads stdin, for example --previous-secret-file - < FILE) " +
			"or SESSION_SECRET_PREVIOUS"}
	case len(given) == 0:
		return srcPrompt, nil
	case p.fileSet && p.file == "-" && isTerminal:
		return "", usageError{"--previous-secret-file - reads stdin, and stdin is a terminal, so the secret would show on " +
			"screen as it is typed. Run the command with no source to get the hidden prompt, or pipe the file in: " +
			"--previous-secret-file - < FILE"}
	case p.fileSet && p.file == "-":
		return srcStdin, nil
	case p.flagSet:
		return srcFlag, nil
	case p.fileSet:
		return srcFile, nil
	}
	return srcEnv, nil
}

// oldSecret is the old SESSION_SECRET as it was read, and where it came from.
// stripped says a trailing newline was removed: only a file or stdin is trimmed,
// because the others carry the value as it is.
type oldSecret struct {
	value    []byte
	src      string
	stripped bool
}

// readPrevious reads the old SESSION_SECRET from src, as resolvePrevious chose
// it, and checks its length. The caller clears the value on a best-effort basis:
// a string made from it, the process environment and the copy DeriveKey makes
// are not cleared.
func readPrevious(src string, p previousInput, sio secretIO) (oldSecret, error) {
	var secret []byte
	var err error
	stripped := false
	switch src {
	case srcPrompt:
		fmt.Fprint(sio.errOut, "Old SESSION_SECRET (input hidden): ")
		secret, err = sio.readHidden()
		fmt.Fprintln(sio.errOut)
		switch {
		case errors.Is(err, io.EOF):
			return oldSecret{}, errors.New("no old SESSION_SECRET entered")
		case err != nil:
			return oldSecret{}, fmt.Errorf("reading the old SESSION_SECRET: %w", err)
		case len(secret) == 0:
			return oldSecret{}, errors.New("no old SESSION_SECRET entered")
		}
	case srcFlag:
		fmt.Fprintln(sio.errOut, "warning: a secret on the command line is visible to other users and in shell history; prefer --previous-secret-file or the prompt")
		secret = []byte(p.flag)
	case srcFile:
		secret, err = readSecretFile(p.file, sio.errOut)
		if err == nil {
			secret, stripped = trimOneNewline(secret)
		}
	case srcStdin:
		secret, err = readBounded(sio.stdin, srcStdin)
		if err == nil {
			secret, stripped = trimOneNewline(secret)
		}
	case srcEnv:
		secret = []byte(p.env)
	}
	if err != nil {
		return oldSecret{}, err
	}

	switch {
	case len(secret) == 0:
		clear(secret)
		return oldSecret{}, fmt.Errorf("the old SESSION_SECRET from %s is empty", src)
	case len(secret) < oldSecretMin:
		clear(secret)
		return oldSecret{}, fmt.Errorf("the old SESSION_SECRET from %s must be at least %d bytes, like SESSION_SECRET", src, oldSecretMin)
	}
	return oldSecret{value: secret, src: src, stripped: stripped}, nil
}

// fileIsTerminal says whether an opened file is a terminal. A seam for the tests.
var fileIsTerminal = func(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// readSecretFile reads the old secret from path. A file readable by anyone but its
// owner is still read, with a warning on errOut. The errors name the path, never
// the content.
func readSecretFile(path string, errOut io.Writer) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("reading --previous-secret-file: %w", err)
	}
	defer f.Close()
	if fileIsTerminal(f) {
		return nil, usageError{"--previous-secret-file names a terminal (for example /dev/stdin), so the secret would show " +
			"on screen as it is typed. Run the command with no source to get the hidden prompt, or pipe the file in: " +
			"--previous-secret-file - < FILE"}
	}
	if info, err := f.Stat(); err == nil && info.Mode().Perm()&0o077 != 0 {
		fmt.Fprintf(errOut, "warning: %s is readable by other users (mode %04o); make it readable by its owner only\n",
			path, info.Mode().Perm())
	}
	return readBounded(f, srcFile)
}

// readBounded reads at most maxOldSecretRead bytes from r. A longer input is
// refused, and the error names no part of it.
func readBounded(r io.Reader, src string) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxOldSecretRead+1))
	if err != nil {
		clear(b)
		return nil, fmt.Errorf("reading the old SESSION_SECRET from %s: %w", src, err)
	}
	if len(b) > maxOldSecretRead {
		clear(b)
		return nil, fmt.Errorf("the old SESSION_SECRET from %s is longer than %d bytes", src, maxOldSecretRead)
	}
	return b, nil
}

// trimOneNewline removes one trailing line ending, LF or CRLF, as a text editor
// or a password manager's copy adds to a file. A second newline is part of the
// value. It reports whether it removed one.
func trimOneNewline(b []byte) ([]byte, bool) {
	if bytes.HasSuffix(b, []byte("\r\n")) {
		return b[:len(b)-2], true
	}
	if bytes.HasSuffix(b, []byte("\n")) {
		return b[:len(b)-1], true
	}
	return b, false
}

// terminalOps are the terminal calls of the hidden prompt, a seam for the tests.
type terminalOps struct {
	in io.Reader // the terminal, read a byte at a time
	// makeRaw turns echo and line editing off, and returns the restore that puts
	// the terminal back. The restore also discards input the terminal has queued
	// and not read, so a paste's later lines do not reach the shell.
	makeRaw func() (restore func() error, err error)
}

// interruptError says the prompt was interrupted by a signal. It names the
// signal and never a value.
type interruptError struct{ sig os.Signal }

func (e interruptError) Error() string {
	return fmt.Sprintf("interrupted (%s) at the prompt; the terminal was restored", signalName(e.sig))
}

// signalName is the name an operator knows a signal by.
func signalName(sig os.Signal) string {
	switch sig {
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGTERM:
		return "SIGTERM"
	case syscall.SIGHUP:
		return "SIGHUP"
	}
	return sig.String()
}

// errControlByte refuses a control character typed or pasted into the prompt. It
// names no value.
var errControlByte = errors.New("control character in the input; type or paste the secret again")

// readHiddenLine reads one line without echo. The terminal goes raw before the
// reader starts, and the restore makeRaw returned runs once on every exit: a line
// read to its end, an error, or a signal (SIGINT, SIGTERM or SIGHUP from outside)
// that arrives while the reader waits. A signal abandons the read; the process is
// about to exit, and the reader goroutine does not restore anything.
func readHiddenLine(t terminalOps, sigs <-chan os.Signal) ([]byte, error) {
	restore, err := t.makeRaw()
	if err != nil {
		return nil, fmt.Errorf("switching the terminal off echo: %w", err)
	}
	type result struct {
		b   []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		b, err := readRawLine(t.in)
		done <- result{b, err}
	}()
	var r result
	var sig os.Signal
	select {
	case r = <-done:
	case sig = <-sigs:
	}
	if err := restore(); err != nil {
		clear(r.b)
		return nil, fmt.Errorf("restoring the terminal: %w", err)
	}
	if sig != nil {
		return nil, interruptError{sig: sig}
	}
	return r.b, r.err
}

// readRawLine reads one line from a terminal in raw mode. term.ReadPassword is
// not used: it reads a zero-byte result as "keep reading", so Ctrl-D at an empty
// prompt hung it. Here the keys are read as bytes: Ctrl-C is an interrupt,
// Ctrl-D at the start of the line is end of file, backspace edits, and Ctrl-U
// clears the line.
//
// Any other control byte marks the line bad: the line is cleared, and the rest of
// it is read and discarded up to its CR, LF, Ctrl-D or end of input, so nothing
// of it is kept. The refusal is errControlByte. Input after that line's end is
// not read here; the terminal restore discards it.
func readRawLine(in io.Reader) ([]byte, error) {
	var line []byte
	bad := false
	one := make([]byte, 1)
	for {
		n, err := in.Read(one)
		if n == 0 {
			if err == nil {
				err = io.EOF // a terminal read that gives no byte is end of file
			}
			if bad {
				clear(line)
				return nil, errControlByte
			}
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return line, nil
			}
			clear(line)
			return nil, err
		}
		switch c := one[0]; {
		case c == '\n' || c == '\r':
			if bad {
				clear(line)
				return nil, errControlByte
			}
			return line, nil
		case c == 0x03: // Ctrl-C
			clear(line)
			return nil, interruptError{sig: os.Interrupt}
		case c == 0x04: // Ctrl-D: end of file at the start of the line, end of the line after it
			if bad {
				clear(line)
				return nil, errControlByte
			}
			if len(line) == 0 {
				return nil, io.EOF
			}
			return line, nil
		case bad:
			// discarding the rest of a bad line
		case c == 0x7f || c == 0x08: // backspace
			if len(line) > 0 {
				line = line[:len(line)-1]
			}
		case c == 0x15: // Ctrl-U: clear the line
			clear(line)
			line = line[:0]
		case c < 0x20:
			clear(line)
			line = line[:0]
			bad = true
		default:
			line = append(line, c)
		}
	}
}

// processIO is the secretIO of this process.
func processIO() secretIO {
	fd := int(os.Stdin.Fd())
	return secretIO{
		out:        os.Stdout,
		errOut:     os.Stderr,
		stdin:      os.Stdin,
		isTerminal: term.IsTerminal(fd),
		readHidden: func() ([]byte, error) {
			sigs := make(chan os.Signal, 1)
			signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			defer signal.Stop(sigs)
			return readHiddenLine(terminalOps{
				in:      os.Stdin,
				makeRaw: func() (func() error, error) { return rawTerminal(fd) },
			}, sigs)
		},
	}
}

// rotateSecrets re-seals every stored secret from previous to current.
func rotateSecrets(ctx context.Context, db *sql.DB, current, previous string, confirm bool, out io.Writer) error {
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
		fmt.Fprintln(out, "nothing to do: every secret is already sealed under this SESSION_SECRET.")
		return nil
	}
	if rep.Applied {
		fmt.Fprintf(out, "Rotated %d secrets to this SESSION_SECRET, and sealed %d plaintext secrets.\n", rep.Rotated, rep.Sealed)
	} else {
		fmt.Fprintf(out, "Would rotate %d secrets to this SESSION_SECRET, and seal %d plaintext secrets.\n", rep.Rotated, rep.Sealed)
	}
	fmt.Fprintf(out, "SESSION_SECRET key id: %s\n", newKey.ID())
	printLocations(out, rep.ByLocation)
	printList(out, "Left as they are (they open under neither key):", rep.Unreadable)
	if !rep.Applied {
		fmt.Fprintln(out, "\nNothing was changed. Run again with --confirm to rotate, and give the old SESSION_SECRET the same way.")
		return nil
	}
	fmt.Fprintln(out, "\nNext: servers waiting in maintenance mode start by themselves within a few seconds; start any server that is not running.")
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
	fmt.Fprintf(out, "Unsealed %d stored secrets. The secret key check now holds the unseal marker: no server seals anything until adopt-secrets-key runs.\n", rep.Unsealed)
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
