package server

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/crewjam/saml"
)

// logSAMLRefusals wraps the middleware's OnError so that every refusal is one
// line with a short reason, and never the response (which holds the person's
// email and name when the assertion is not encrypted).
//
// The line is a WARN: something the sender did, whose reason is capped (a status
// value, an XML parser error or an element name comes from the sender, and the
// ACS is unauthenticated: see capLogText). One refusal is the one exception: the
// help desk could not record the assertion, which is its own fault and is an
// ERROR. It is still one line, and the person is answered the same.
func logSAMLRefusals(next func(http.ResponseWriter, *http.Request, error)) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		if errors.Is(err, errSAMLLedgerFailed) {
			slog.Error("SAML sign-in failed", "path", r.URL.Path, "reason", samlRefusalReason(err))
		} else {
			slog.Warn("SAML sign-in refused", "path", r.URL.Path, "reason", samlRefusalReason(err))
		}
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
	return capLogText(err.Error())
}
