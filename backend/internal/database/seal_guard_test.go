package database_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Only the sealing code and the start's check seal a value. Every other writer
// goes through database.SealSecret, which checks the key the check row names
// under a lock. A direct Seal elsewhere would store under a key nothing checks.
func TestSealGuard_OnlyTheSealingCodeSeals(t *testing.T) {
	internal, err := filepath.Abs("..")
	require.NoError(t, err)
	allowed := func(rel string) bool {
		return strings.HasPrefix(rel, "atrest"+string(filepath.Separator)) ||
			strings.HasPrefix(rel, "testutil"+string(filepath.Separator)) ||
			strings.HasPrefix(rel, "database"+string(filepath.Separator)+"atreststore"+string(filepath.Separator)) ||
			rel == filepath.Join("database", "seal.go")
	}
	var offenders []string
	err = filepath.WalkDir(internal, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, err := filepath.Rel(internal, path)
		if err != nil || allowed(rel) {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(src), ".Seal(") {
			offenders = append(offenders, rel)
		}
		return nil
	})
	require.NoError(t, err)
	require.Empty(t, offenders, "these call Seal directly: use database.SealSecret")
}
