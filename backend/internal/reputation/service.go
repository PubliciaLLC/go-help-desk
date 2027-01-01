package reputation

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/singleflight"
)

// ManualRefreshFloor is the shortest interval between staff-triggered re-checks of
// a hash. It applies whatever the configured interval, "never" included, so a
// button cannot burn the operator's quota
// (TestService_RefreshIsRefusedInsideTheWeeklyFloor).
const ManualRefreshFloor = 7 * 24 * time.Hour

// The two refusals a manual re-check can come back with. Both are ordinary
// outcomes rather than failures — a handler turns them into an explanation,
// not an incident.
var (
	// ErrTooSoon: this hash was checked inside the floor above.
	ErrTooSoon = errors.New("reputation: checked too recently")

	// ErrDetectionIsFinal: the stored verdict cannot change (a detection, or a "known"
	// catalogue entry), so a re-check would waste a lookup. The name is kept for
	// callers that compare it with errors.Is (TestService_RefreshIsRefusedOnADetection).
	ErrDetectionIsFinal = errors.New("reputation: a detection is not re-checked")
)

// ErrNotCached is what a Store returns when it holds no verdict for a
// (hash, provider) pair. A miss must be distinguishable from a verdict: a
// caller that cannot tell "no answer" from "an answer of clean" renders the
// first as the second, which is the defect this whole package exists to
// prevent.
var ErrNotCached = errors.New("reputation: no cached verdict")

// Store is the verdict cache, keyed by hash and provider.
//
// Narrow on purpose — two methods crossing a package boundary — so that the
// database adapter can live in internal/database without this package
// importing it.
type Store interface {
	Get(ctx context.Context, sha256, provider string) (Reputation, error)
	Put(ctx context.Context, sha256, provider string, rep Reputation) error
}

// Service is the get-or-lookup orchestration: the cache, the budget and one
// provider, in that order.
type Service struct {
	// Now is injected so that "is this verdict older than a fortnight" is
	// testable without waiting a fortnight. Nil means time.Now. Same field,
	// and the same reason, as Budget.Now.
	Now func() time.Time

	// RefreshAfter is how old a non-final verdict may be before GetOrLookup re-fetches.
	// Zero means never, not "older than zero", which would make every verdict stale.
	// Read per request from admin.Service.ReputationRefreshInterval
	// (TestService_NeverMeansNoAutomaticRefetch).
	RefreshAfter time.Duration

	// Deadline: no lookup starts after it, and one started must finish by it; zero is no
	// bound. The client timeout bounds one call, not a page render with several
	// providers and files, so pass one instant for the whole request. It does not bound
	// cache reads (TestService_APassedDeadlineStillServesTheCache,
	// TestService_ADeadlineCutsALookupInFlight).
	Deadline time.Time

	// Group collapses concurrent lookups of one (provider, hash); nil means no
	// collapsing. Wire the same Group into every Service for the life of the process,
	// as Server does with Budget: a per-Service one sees only one caller.
	Group *singleflight.Group

	provider Provider
	store    Store
	budget   *Budget
}

// NewService wires a provider to its cache and its budget.
func NewService(provider Provider, store Store, budget *Budget) *Service {
	return &Service{provider: provider, store: store, budget: budget}
}

// Provider is the asked service's name, as in attachment_reputation.provider.
// Exported so a caller holding several attributes each answer correctly.
func (s *Service) Provider() string { return s.provider.Name() }

// final reports whether a verdict is one there is nothing left to learn from
// re-asking about. Both automatic expiry and the manual re-check are decided
// on it, so the two cannot drift apart.
func final(s State) bool { return s == Detected || s == Known }

// GetOrLookup returns the stored verdict, fetching if there is none or it is older
// than RefreshAfter and the budget allows. A detection and a "known" file never
// expire (TestService_AVerdictPastTheIntervalIsRefetched,
// TestService_ADetectionNeverExpires).
func (s *Service) GetOrLookup(ctx context.Context, sha256 string) (Reputation, error) {
	provider := s.provider.Name()

	stored, err := s.store.Get(ctx, sha256, provider)
	switch {
	case err == nil && !s.stale(stored):
		return stored, nil

	case err == nil:
		// Past its interval. The stored verdict stays the fallback: a
		// re-check that cannot be made — no budget, provider down — must not
		// delete a real answer from the page. "Clean, checked three weeks ago"
		// is worth more to the person reading it than "not checked yet", and
		// the row carries the date for them to judge it by.
		fresh, ferr := s.lookup(ctx, sha256)
		if fresh.State == Unavailable {
			return stored, ferr
		}
		return fresh, ferr

	case !errors.Is(err, ErrNotCached):
		return unavailable(fmt.Errorf("reading cached verdict: %w", err))
	}

	return s.lookup(ctx, sha256)
}

// Refresh re-checks one hash because a person asked. It refuses with ErrNotCached
// (never looked up), ErrDetectionIsFinal or ErrTooSoon (inside a week), and the
// budget still applies. Every refusal returns the verdict on file
// (TestService_RefreshStillObeysTheBudget).
func (s *Service) Refresh(ctx context.Context, sha256 string) (Reputation, error) {
	provider := s.provider.Name()

	stored, err := s.store.Get(ctx, sha256, provider)
	switch {
	case errors.Is(err, ErrNotCached):
		return unavailable(err)
	case err != nil:
		return unavailable(fmt.Errorf("reading cached verdict: %w", err))
	}

	if final(stored.State) {
		return stored, ErrDetectionIsFinal
	}
	// A zero FetchedAt is a verdict whose age nobody recorded. It cannot come
	// from the database — attachment_reputation.fetched_at is NOT NULL — and
	// refusing a person on a timestamp that does not exist would make the
	// control dead with no way to tell why. The budget still applies.
	if !stored.FetchedAt.IsZero() {
		if age := s.now().Sub(stored.FetchedAt); age < ManualRefreshFloor {
			return stored, fmt.Errorf("reputation: checked %v ago: %w", age.Round(time.Minute), ErrTooSoon)
		}
	}

	fresh, ferr := s.lookup(ctx, sha256)
	if fresh.State == Unavailable {
		if ferr == nil {
			// The provider answered, and the answer was "no answer" — an
			// in-progress scan, say. Nothing is stored and nothing changed,
			// and the caller asked for an action rather than a render, so it
			// has to be told the action did not happen.
			ferr = fmt.Errorf("reputation: %s had no answer to the re-check", provider)
		}
		return stored, ferr
	}
	return fresh, ferr
}

// stale reports whether a verdict has passed its refresh interval. Exempt: checking
// off, Detected, Known, or no fetch time (read as year one it would be stale on
// every render and burn the allowance)
// (TestService_AVerdictWithNoFetchTimeIsNotStale, TestKnown_NeverExpires).
func (s *Service) stale(rep Reputation) bool {
	switch {
	case s.RefreshAfter <= 0, final(rep.State), rep.FetchedAt.IsZero():
		return false
	}
	return s.now().Sub(rep.FetchedAt) >= s.RefreshAfter
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// lookup spends budget, asks the provider and stores the answer, through Group when
// set. GetOrLookup and the manual re-check share it so both spend and store by the
// same rules (TestService_UnavailableIsNeverStored).
func (s *Service) lookup(ctx context.Context, sha256 string) (Reputation, error) {
	if s.Group == nil {
		return s.doLookup(ctx, sha256)
	}
	// Keyed on provider too: Group is shared across every provider's Service,
	// not just this one, so two different providers asked about the same
	// hash at the same time must not collapse into a single call — they are
	// different questions with different answers.
	key := s.provider.Name() + ":" + sha256
	// Detached from this caller's cancellation on purpose: other callers share this
	// call's outcome, and the leader's disconnect must not abort it. doLookup applies
	// s.Deadline, so it stays bounded
	// (TestGetOrLookup_OneCallersCancellationDoesNotAbortAnotherLiveCallers).
	detached := context.WithoutCancel(ctx)
	v, err, _ := s.Group.Do(key, func() (any, error) {
		return s.doLookup(detached, sha256)
	})
	// doLookup always returns a Reputation on both its success and error
	// paths (see unavailable), never a bare nil, so this assertion cannot
	// fail — Do's signature is the only reason it exists at all.
	return v.(Reputation), err
}

// doLookup is the actual outbound call lookup collapses concurrent callers
// into.
func (s *Service) doLookup(ctx context.Context, sha256 string) (Reputation, error) {
	provider := s.provider.Name()

	// The caller's context, kept apart from the deadline-bound one: the deadline binds
	// the third-party call only. Writing the verdict under it would fail to cache an
	// answer that arrived just in time and spend the lookup again
	// (TestService_AVerdictInsideTheBudgetIsStillCached).
	store := ctx

	if !s.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, s.Deadline)
		defer cancel()
		if ctx.Err() != nil {
			// Already spent by an earlier provider or an earlier attachment in
			// the same request. Nothing goes out, and nothing is taken off the
			// operator's allowance for a call that was never made — the budget
			// counts requests to a third party, and there is no request here.
			return unavailable(fmt.Errorf("reputation: %s was not asked: %w", provider, ErrDeadlinePassed))
		}
	}

	if err := s.budget.Spend(provider); err != nil {
		// The page says "not checked yet" and renders; an exhausted budget is
		// not an error the reader needs to see.
		return unavailable(err)
	}

	rep, err := s.provider.Lookup(ctx, sha256)
	if err == nil && !rep.State.known() {
		// Refuse an unknown state here, ahead of both the column and the screen. The
		// database CHECK alone would reject the write but still hand the caller an empty
		// state that renders as a fine file
		// (TestService_AStateTheDatabaseWouldRefuseIsNeitherStoredNorReturned).
		err = fmt.Errorf("provider %s returned an unknown state %q", provider, rep.State)
	}
	if err != nil || rep.State == Unavailable {
		// Unavailable is never written. A verdict is kept forever, so caching
		// a transient failure would freeze it permanently: a file whose scan
		// was in progress the first time anyone looked would read "no answer"
		// for the life of the instance. The next lookup tries again, which is
		// what makes a rate-limited render cost nothing permanent.
		return unavailable(err)
	}

	if err := s.store.Put(store, sha256, provider, rep); err != nil {
		// The verdict is good even though we failed to keep it, so it is
		// returned; the operator still gets the reason the cache did not take.
		return rep, fmt.Errorf("caching verdict: %w", err)
	}
	return rep, nil
}
