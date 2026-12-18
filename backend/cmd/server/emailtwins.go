package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

// twinRows lists every row whose address is shared, ignoring case, with another
// row, in the order migration 000090 ranks them: a live row first, then the
// exactly lower-case spelling, then a row SAML did not create, then the oldest,
// then the lower id. Rank 1 keeps the address; every deleted row after it is
// retired; a group with more than one live row stops the migration, and every
// live row in it is what the operator must decide about.
//
// It reads only columns that exist at every schema version, so it runs on this
// build against a database that is not migrated yet.
const twinRows = `
SELECT id, email, role, saml_subject <> '' AS saml, created_at, deleted_at,
       row_number() OVER w AS rn,
       count(*) FILTER (WHERE deleted_at IS NULL) OVER (PARTITION BY lower(email)) AS live
FROM users
WHERE lower(email) IN (SELECT lower(email) FROM users GROUP BY 1 HAVING count(*) > 1)
WINDOW w AS (PARTITION BY lower(email)
             ORDER BY (deleted_at IS NULL) DESC, (email = lower(email)) DESC,
                      (saml_subject = '') DESC, created_at, id)
ORDER BY lower(email), rn`

// nonASCIIRows counts the rows whose address holds a character outside ASCII.
// Postgres lower() follows the database's locale and Go's does not, so these are
// the rows where the two could disagree about a spelling.
const nonASCIIRows = `SELECT count(*) FROM users WHERE email ~ '[^[:ascii:]]'`

// emailTwins is "server email-twins" with no argument: it lists the accounts that hold one
// address in different capitals and says what migration 000090 does with each
// row (keep, retire, or BLOCKS UPGRADE). It writes nothing. The exit status is
// 1 while a group has more than one live account, which is what stops the
// upgrade, and 0 otherwise, so a script can gate the upgrade on it. The operator
// resolves a live pair with "email-twins rename" or "email-twins retire"
// (emailtwins_fix.go), or in the running 1.2 or beta web UI; nothing here
// chooses for them.
func emailTwins(ctx context.Context, out io.Writer) (int, error) {
	cfg, err := config.Load()
	if err != nil {
		return 0, fmt.Errorf("loading config: %w", err)
	}
	pool, err := database.New(ctx, cfg.DatabaseURL, "go-help-desk-cli")
	if err != nil {
		return 0, fmt.Errorf("connecting to the database: %w", err)
	}
	defer pool.Close()
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()

	rows, err := db.QueryContext(ctx, twinRows)
	if err != nil {
		return 0, fmt.Errorf("listing addresses: %w", err)
	}
	defer rows.Close()

	var (
		lastGroup       string
		groups, blocked int
		listed          strings.Builder
	)
	for rows.Next() {
		var (
			id          string
			email, role string
			saml        bool
			created     time.Time
			deleted     *time.Time
			rn, live    int
		)
		if err := rows.Scan(&id, &email, &role, &saml, &created, &deleted, &rn, &live); err != nil {
			return 0, fmt.Errorf("reading a row: %w", err)
		}
		group := strings.ToLower(email)
		if group != lastGroup {
			lastGroup = group
			groups++
			if live > 1 {
				blocked++
			}
			fmt.Fprintf(&listed, "\n%s\n", escaped(group))
		}
		state, action := "live", "keep"
		switch {
		case deleted != nil && rn == 1 && live == 0:
			state, action = "deleted", "keep"
		case deleted != nil:
			state, action = "deleted", "retire"
		case live > 1:
			action = "BLOCKS UPGRADE"
		}
		samlText := "no"
		if saml {
			samlText = "yes"
		}
		fmt.Fprintf(&listed, "  %s  %-30s  %-7s  %-8s  created %s  SAML-created: %s  -> %s\n",
			id, escaped(email), state, role, created.UTC().Format("2006-01-02"), samlText, action)
		if action == "BLOCKS UPGRADE" {
			// The two ways out for this account, by its id, as typed after
			// "docker compose run --rm --no-deps app". Neither is run for the
			// operator and nothing says which of the pair to pick.
			fmt.Fprintf(&listed, "      to give it another address:  email-twins rename %s <new-address>\n", id)
			fmt.Fprintf(&listed, "      to delete it:                email-twins retire %s\n", id)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("listing addresses: %w", err)
	}

	var nonASCII int
	if err := db.QueryRowContext(ctx, nonASCIIRows).Scan(&nonASCII); err != nil {
		return 0, fmt.Errorf("counting non-ASCII addresses: %w", err)
	}

	if groups == 0 {
		fmt.Fprintln(out, "no twins: no two accounts hold one address in different capitals (migration 000090 makes the schema refuse them).")
	} else {
		fmt.Fprint(out, "Accounts that hold one address in different capitals. Migration 000090 keeps the first row of each group, retires the deleted rows after it (address becomes deleted-<id>@invalid, SAML and OIDC subjects cleared), and refuses to run while a group has more than one live account.\n")
		fmt.Fprint(out, listed.String())
		fmt.Fprintf(out, "\n%d groups, %d blocks the upgrade.\n", groups, blocked)
		if blocked > 0 {
			fmt.Fprintln(out, "For each blocking group, give one account another address (rename) or delete the one you do not want (retire; it then becomes a deleted twin, which the migration retires). Each command is a dry run until you add --confirm, and acts on the one account whose id you name. Then run this again.")
		}
	}
	if nonASCII > 0 {
		fmt.Fprintf(out, "%d address(es) contain characters outside ASCII; their lower-casing depends on the database locale.\n", nonASCII)
	}
	if blocked > 0 {
		return 1, nil
	}
	return 0, nil
}

// escaped is stored text made safe to print on an operator's terminal: control
// characters (newline, escape, carriage return, bidirectional overrides) come
// out as backslash escapes, so the text can neither move the cursor nor start a
// line of its own. A name or address is set by the account holder.
func escaped(s string) string {
	q := strconv.Quote(s)
	return q[1 : len(q)-1]
}
