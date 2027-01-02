package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The name check refuses a bad name before it reads the accepted-types setting,
// so these cases need no database.
func TestCheckUpload_RefusesABadName(t *testing.T) {
	for name, filename := range map[string]string{
		"not UTF-8":             "a\xff.txt",
		"a NUL":                 "a\x00.txt",
		"a bidi override":       "a\u202etxt.exe",
		"longer than the limit": strings.Repeat("a", maxFilenameBytes) + ".txt",
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			_, _, ok := (&Server{}).checkUpload(w, httptest.NewRequest(http.MethodPost, "/", nil), filename)
			require.False(t, ok)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Contains(t, w.Body.String(), "invalid_filename")
		})
	}
}
