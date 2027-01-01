// Package reputation asks a third-party service what it knows about a file, by
// SHA-256 alone. It sits beside internal/antivirus because it is a network call,
// which internal/domain may not import. A failed, timed-out or out-of-quota lookup
// is Unavailable, never Clean (TestLookup_NeverReportsCleanWithoutAnAnswer).
// Nothing here uploads a file: submitting a customer's document is a different
// feature and is deliberately not built.
package reputation

import (
	"context"
	"time"
)

// State is what the provider was able to say. Six cases, and the distinctions
// between them are the whole value of the type.
type State string

const (
	// Unseen: the provider has no record of this hash at all. Not a verdict.
	Unseen State = "unseen"

	// Unscanned: the provider knows the hash but holds no verdict for it —
	// MetaDefender's 404011, "scanned as a private file and we do not store
	// the file". Neither Unseen nor Clean, and it must never collapse into
	// either.
	Unscanned State = "unscanned"

	// Clean: the lookup completed and no engine flagged the file. Only ever
	// reachable from a completed lookup.
	Clean State = "clean"

	// Detected: at least one engine flagged it.
	Detected State = "detected"

	// Unavailable: no answer. Unreachable, timed out, rate-limited, quota
	// exhausted, bad key. A state and not an error return, so that a caller
	// which forgets to check err still cannot render a failure as "no
	// detections".
	Unavailable State = "unavailable"

	// Known: a named feed has this hash catalogued; the file is not scanned. It is the
	// one state where reassurance is right, as a feed made a positive claim. "known",
	// NOT "known good": NSRL catalogues hacking tools too, while PolySwarm's
	// microsoft_windows is a signature assertion. A renderer must show WHICH feed is
	// speaking (KnownFeeds; TestKnown_WithNoFeedIsNotKnown).
	Known State = "known"
)

// Provider names. These are the values stored in
// attachment_reputation.provider and the names the per-provider settings are
// spelled with, so they are constants rather than literals: the column and the
// settings have to agree on the spelling, and a typo in either silently makes
// a cached verdict unreachable.
const (
	ProviderVirusTotal   = "virustotal"
	ProviderMetaDefender = "metadefender"
	ProviderPolySwarm    = "polyswarm"
	ProviderCIRCL        = "circl"
)

// providerFacts is everything known about a service by name alone. One table so that
// adding a provider forces every question to be answered; a name with no entry fails
// closed (TestProviderNames_HoldsEveryValidProvider).
type providerFacts struct {
	// displayName is the name as a person reads it, and it is what attributes
	// a verdict on screen.
	displayName string

	// needsKey is whether a lookup is possible at all without an API key.
	//
	// True for the three commercial services, where the key is the operator's
	// account and there is nothing to ask without one. False for CIRCL, which
	// is a public catalogue with no authentication: requiring a key there
	// would disable it forever, since there is no key an operator could
	// possibly supply.
	needsKey bool
}

// providerByName is the table. Unexported and read-only; see CanLookup,
// DisplayName and ValidProvider, which are the only readers.
func providerByName(name string) (providerFacts, bool) {
	switch name {
	case ProviderVirusTotal:
		return providerFacts{displayName: "VirusTotal", needsKey: true}, true
	case ProviderMetaDefender:
		return providerFacts{displayName: "MetaDefender", needsKey: true}, true
	case ProviderPolySwarm:
		return providerFacts{displayName: "PolySwarm", needsKey: true}, true
	case ProviderCIRCL:
		// "CIRCL" and not "CIRCL hashlookup", because this name goes into
		// sentences that attribute a claim — "CIRCL has no record of this
		// SHA-256" — and the organisation is what is making it. The full
		// attribution the CC-BY licence asks for ("Hash reputation data from
		// CIRCL hashlookup, Computer Incident Response Center Luxembourg,
		// CC-BY-4.0") is UI copy, not a display name.
		return providerFacts{displayName: "CIRCL", needsKey: false}, true
	}
	return providerFacts{}, false
}

// CanLookup reports whether a provider can be asked at all: the commercial three
// need a key, CIRCL none, an unknown name never. It fails closed on a commercial
// provider enabled by hand with no key. Decide it here, by provider, not with an
// empty-key check at the call site (that left CIRCL dead). The key is only compared
// with "" (TestCanLookup).
func CanLookup(providerName, apiKey string) bool {
	p, ok := providerByName(providerName)
	if !ok {
		return false
	}
	return !p.needsKey || apiKey != ""
}

// DisplayName is the provider's name as a person reads it.
//
// Here rather than on the Provider interface because it is a property of the
// name, not of a configured client: the payload needs it wherever a verdict
// came from, including one read straight out of the cache with no client
// built.
func DisplayName(providerName string) string {
	if p, ok := providerByName(providerName); ok {
		return p.displayName
	}
	// Empty, not the raw value: the setting is operator-typed and would read as a
	// service that said something ("xyzzy has never seen this file"). The caller falls
	// back to unattributed wording (TestDisplayName).
	return ""
}

// ValidProvider reports whether name is a provider this build can talk to.
//
// Next to the constants rather than in a caller, so a fifth implementation
// cannot leave the question behind. It is the predicate ProviderNames is
// checked against: a name in that list that this returns false for is a
// provider the settings reach and no lookup can serve.
func ValidProvider(name string) bool {
	_, ok := providerByName(name)
	return ok
}

// known reports whether s is one of the six declared states.
//
// The zero value is not one of them, which is the case that matters: an
// uninitialised Reputation has State "" and would otherwise travel all the way
// to a renderer that has no branch for it and draws it as safe.
func (s State) known() bool {
	switch s {
	case Unseen, Unscanned, Clean, Detected, Known, Unavailable:
		return true
	}
	return false
}

// Reputation is one provider's answer about one hash. Detected, Total and ThreatName
// mean something only for Detected or Clean; otherwise zero means "not recorded",
// never "nothing found", and the column is NULL. Known is never scanned, so it has
// no counts (TestPolySwarm_NullDetectionsIsNotZeroOfZero).
type Reputation struct {
	State      State
	Detected   int    // engines flagging it
	Total      int    // engines that ran
	ThreatName string // the provider's name for it, may be empty

	// KnownFeeds names the feeds carrying the file, set only when State is Known. They
	// are the evidence for how much the claim is worth, so "known" with no feed is not
	// allowed (TestKnown_WithNoFeedIsNotKnown). Sorted and de-duplicated by the
	// provider; spelled as the provider spells them.
	KnownFeeds []string

	// AnalysedAt is when the PROVIDER last analysed the file, not when we
	// asked. Nil when they never did, or did not say. When we asked is
	// attachment_reputation.fetched_at, which is our own clock and always
	// known.
	AnalysedAt *time.Time

	// FetchedAt is when WE last fetched the verdict; both expiry rules use it. Read-side
	// only: Put ignores it in favour of the database clock. Zero means unknown age,
	// treated as "do not re-fetch" (TestService_AVerdictWithNoFetchTimeIsNotStale).
	FetchedAt time.Time
}

// Provider is one reputation service. LinkURL makes no request and needs no key: a
// link to that provider's report (the link every attachment carries is HashLink).
// Lookup returns Unavailable on any error, never failing open; the error is for the
// operator, the State for the screen (TestLookup_NeverReportsCleanWithoutAnAnswer).
type Provider interface {
	Name() string
	Lookup(ctx context.Context, sha256 string) (Reputation, error)
	LinkURL(sha256 string) string
}
