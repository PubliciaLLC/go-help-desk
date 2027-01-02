package auditstore

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The same filter is written three times in queries/audit.sql, because each
// statement has to plan differently (see SearchAuditLogText). A condition added
// to one and not the others would make a page and its total disagree, or make a
// filter stop applying as soon as q is set. Comments and layout may differ.
func TestSearchQueries_ShareOneFilter(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "queries", "audit.sql"))
	require.NoError(t, err)

	comment := regexp.MustCompile(`(?m)--.*$`)
	// Everything between WHERE and whatever each statement does next.
	filter := func(name string) string {
		t.Helper()
		_, rest, found := strings.Cut(string(raw), "-- name: "+name+" ")
		require.True(t, found, "no query named %s", name)
		rest, _, _ = strings.Cut(rest, "-- name: ")
		sql := strings.Join(strings.Fields(comment.ReplaceAllString(rest, "")), " ")
		m := regexp.MustCompile(`FROM audit_log (?:LEFT JOIN audit_role_snapshot AS snap ON snap\.id = audit_log\.actor_id )?WHERE (.*?) (ORDER BY (?:audit_log\.)?created_at|LIMIT sqlc\.arg\(count_cap\))`).FindStringSubmatch(sql)
		require.NotNil(t, m, "no filter found in %s", name)
		return m[1]
	}

	want := filter("SearchAuditLog")
	require.Contains(t, want, "exclude_actions", "the cut must reach the last condition")
	require.Equal(t, want, filter("SearchAuditLogText"))
	require.Equal(t, want, filter("CountAuditLog"))
}
