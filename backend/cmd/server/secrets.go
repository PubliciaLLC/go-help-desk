package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
)

// secretsSubcommands are the operator commands for secrets at rest. They run
// instead of the server, and each is a dry run unless --confirm is given.
var secretsSubcommands = []string{"rotate-secrets", "adopt-secrets-key", "unseal-secrets"}

// secretsCommand runs one secrets command from the command line. The database
// connection is named go-help-desk-cli, which is how the fence tells the command
// from a running server.
//
// SESSION_SECRET is the key the commands work under. SESSION_SECRET_PREVIOUS is
// read here only, by rotate-secrets: the server never reads it.
func secretsCommand(ctx context.Context, name string, args []string, out io.Writer) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(out)
	confirm := fs.Bool("confirm", false, "make the change; without it the command only reports what it would do")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("usage: /app/server %s [--confirm]: %w", name, err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("usage: /app/server %s [--confirm]", name)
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
		return rotateSecrets(ctx, sqlDB, cfg.SessionSecret, os.Getenv("SESSION_SECRET_PREVIOUS"), *confirm, out)
	case "adopt-secrets-key":
		return adoptSecretsKey(ctx, sqlDB, cfg.SessionSecret, *confirm, out)
	case "unseal-secrets":
		return unsealSecrets(ctx, sqlDB, cfg.SessionSecret, *confirm, out)
	}
	return fmt.Errorf("unknown secrets command %q", name)
}

// rotateSecrets re-seals every stored secret from previous to current.
func rotateSecrets(ctx context.Context, db *sql.DB, current, previous string, confirm bool, out io.Writer) error {
	if previous == "" {
		return errors.New("SESSION_SECRET_PREVIOUS must hold the SESSION_SECRET the stored secrets were sealed under")
	}
	newKey, err := atrest.DeriveKey(current)
	if err != nil {
		return fmt.Errorf("SESSION_SECRET: %w", err)
	}
	oldKey, err := atrest.DeriveKey(previous)
	if err != nil {
		return fmt.Errorf("SESSION_SECRET_PREVIOUS: %w", err)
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
		fmt.Fprintln(out, "\nNothing was changed. Run again with --confirm to rotate.")
		return nil
	}
	fmt.Fprintln(out, "\nNext: start the replicas with this SESSION_SECRET, then remove SESSION_SECRET_PREVIOUS.")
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
