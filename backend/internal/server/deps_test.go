package server

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// Every field of Deps but Passkeys is required. Reflection, so that a field
// added without a line in check fails here.
func TestNew_NamesEveryMissingDependency(t *testing.T) {
	s, err := New(Deps{})
	require.Nil(t, s)
	require.Error(t, err)
	for _, f := range reflect.VisibleFields(reflect.TypeOf(Deps{})) {
		if f.Name == "Passkeys" {
			require.NotRegexp(t, `\bPasskeys\b`, err.Error())
			continue
		}
		require.Regexp(t, `\b`+f.Name+`\b`, err.Error())
	}
}
