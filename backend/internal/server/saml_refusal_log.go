package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/crewjam/saml"
)

// samlRefusalReasonMax caps the logged reason. Most library reasons are fixed
// text, but a status value, an XML parser error or an element name comes from
// the sender, and the ACS is unauthenticated.
const samlRefusalReasonMax = 200

// logSAMLRefusals wraps the middleware's OnError so that every refusal is one
// WARN line with a short reason, and never the response (which holds the
// person's email and name when the assertion is not encrypted).
func logSAMLRefusals(next func(http.ResponseWriter, *http.Request, error)) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		slog.Warn("SAML sign-in refused", "path", r.URL.Path, "reason", samlRefusalReason(err))
		next(w, r, err)
	}
}

func samlRefusalReason(err error) string {
	var invalid *saml.InvalidResponseError
	if errors.As(err, &invalid) {
		if invalid.PrivateErr == nil {
			return "invalid response"
		}
		err = invalid.PrivateErr
	}
	s := strings.ToValidUTF8(err.Error(), "?")
	if len(s) > samlRefusalReasonMax {
		s = strings.ToValidUTF8(s[:samlRefusalReasonMax], "") + "…"
	}
	return s
}
