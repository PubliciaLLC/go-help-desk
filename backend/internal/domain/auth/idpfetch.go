package auth

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Every document the app fetches from an identity provider (SAML metadata, OIDC
// discovery, the OIDC key set, the OIDC token exchange) goes through one client,
// so the rules are written once:
//
//   - the caller's TLS roots (a test gives a client that trusts its server);
//   - a timeout, so an IdP that accepts the connection and stalls cannot hang a
//     reload;
//   - a cap on every body, so one that streams for ever cannot fill memory;
//   - an https start URL is never redirected to anything but https, at any load.
//
// NOT address-guarded, on purpose, and so not internal/safehttp: a self-hosted
// IdP on a private network is a normal topology, and refusing private addresses
// would break working installs. The exposure is bounded by the timeout, the cap,
// and by not echoing a fetch error back to the caller (the handlers answer with
// fixed sentences). Webhook targets ARE guarded, because those are external by
// definition.

// maxIdPRedirects is how many redirects an https URL may follow, the same count
// net/http allows by default.
const maxIdPRedirects = 10

// errIdPResponseTooLarge is the error a body read fails with once it passes the
// cap. The error that carries it names the cap.
var errIdPResponseTooLarge = errors.New("IdP response is too large")

type responseTooLarge struct{ max int64 }

func (e responseTooLarge) Error() string {
	if e.max > 0 && e.max%(1<<20) == 0 {
		return fmt.Sprintf("the response is larger than %d MiB", e.max>>20)
	}
	return fmt.Sprintf("the response is larger than %d bytes", e.max)
}

func (e responseTooLarge) Is(target error) bool { return target == errIdPResponseTooLarge }

// idpClient is the client every IdP document fetch uses. base supplies the TLS
// roots and any proxy settings (its Transport; nil means the default transport)
// and is not changed. timeout bounds a whole request, except that a shorter
// timeout on base is kept. maxBytes caps each response body. start is the URL the
// fetch begins at: for an https one, no redirect may leave https. A start that is
// not https (a stored legacy http URL) keeps the default redirect policy, as it
// always has.
func idpClient(base *http.Client, timeout time.Duration, maxBytes int64, start *url.URL) *http.Client {
	c := &http.Client{}
	var next http.RoundTripper
	if base != nil {
		*c = *base
		next = base.Transport
	}
	if c.Timeout <= 0 || c.Timeout > timeout {
		c.Timeout = timeout
	}
	c.Transport = cappedTransport{max: maxBytes, next: next}
	if start != nil && start.Scheme == "https" {
		host := start.Host
		// The default policy follows a redirect to http, which would put what the
		// fetch trusts back in the clear: whoever is on that path could swap a
		// signing certificate, an endpoint or a key. The refusal names the host
		// and says what to change. No response carries the redirect target; the
		// log may, because the client's error does.
		c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" {
				return fmt.Errorf("the identity provider URL on %s redirects to %s, which is not https: an https URL must not redirect to http, so change the saved URL to its final https address", host, req.URL.Scheme)
			}
			if len(via) >= maxIdPRedirects {
				return fmt.Errorf("stopped after %d redirects", maxIdPRedirects)
			}
			return nil
		}
	}
	return c
}

// cappedTransport hands back response bodies that fail once more than max bytes
// are read. go-oidc reads discovery and the key set with io.ReadAll, so the
// client it is given is the only place a bound can go.
type cappedTransport struct {
	max  int64
	next http.RoundTripper // nil means http.DefaultTransport
}

func (t cappedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}
	resp, err := next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &cappedBody{ReadCloser: resp.Body, left: t.max, max: t.max}
	return resp, nil
}

// cappedBody reads at most left bytes; one more byte is an error.
type cappedBody struct {
	io.ReadCloser
	left int64
	max  int64 // what the cap was, for the error
}

func (b *cappedBody) Read(p []byte) (int, error) {
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.ReadCloser.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		return n, responseTooLarge{max: b.max}
	}
	return n, err
}
