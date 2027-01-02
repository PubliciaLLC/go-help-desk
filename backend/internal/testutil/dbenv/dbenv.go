// Package dbenv says where the database tests' database is, and what a test does
// when there is none. It is stdlib only so that internal tests in package database
// can import it (testutil imports database).
package dbenv

import (
	"os"
	"testing"
)

type verdict int

const (
	run verdict = iota
	skip
	fail
)

// decide returns what a test that needs a database does. A non-empty URL runs it.
// With no URL, CI=true means the job was meant to have a database and the test fails,
// unless the job says it runs without one on purpose (TEST_DATABASE_OPTIONAL=1).
// Anywhere else the test is skipped.
func decide(url, ci, optional string) verdict {
	if url != "" {
		return run
	}
	if ci == "true" && optional != "1" {
		return fail
	}
	return skip
}

// URL returns TEST_DATABASE_URL for a test that needs a database. See decide.
func URL(t testing.TB) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	switch decide(url, os.Getenv("CI"), os.Getenv("TEST_DATABASE_OPTIONAL")) {
	case skip:
		t.Skip("TEST_DATABASE_URL not set — skipping integration test")
	case fail:
		t.Fatal("TEST_DATABASE_URL is not set and CI=true: this job was meant to have a database.\n" +
			"Set TEST_DATABASE_URL, or TEST_DATABASE_OPTIONAL=1 for a job that runs without one on purpose.")
	}
	return url
}
