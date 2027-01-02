package database

import "strings"

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscapeLike makes s match itself, and only itself, in a LIKE or ILIKE
// pattern: %, _ and the escape character stop being special, so searching for
// "50%" finds "50%" rather than everything that starts with "50".
func EscapeLike(s string) string { return likeEscaper.Replace(s) }
