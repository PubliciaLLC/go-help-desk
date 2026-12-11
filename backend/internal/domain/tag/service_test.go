package tag

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// notFoundStore is a Store whose delete and restore find nothing.
type notFoundStore struct{ Store }

func (notFoundStore) SoftDelete(_ context.Context, id uuid.UUID) error {
	return fmt.Errorf("tag %s: %w", id, ErrNotFound)
}

func (notFoundStore) Restore(_ context.Context, id uuid.UUID) error {
	return fmt.Errorf("tag %s: %w", id, ErrNotFound)
}

// #528: the store says a tag was not there, and the service lets that reach
// the handler, which answers 404 off the sentinel.
func TestDeleteAndRestore_UnknownTagIsErrNotFound(t *testing.T) {
	svc := NewService(notFoundStore{})
	ctx := context.Background()

	for name, err := range map[string]error{
		"delete":  svc.Delete(ctx, uuid.New()),
		"restore": svc.Restore(ctx, uuid.New()),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: got %v, want ErrNotFound", name, err)
		}
	}
}

func TestResolve_EmptyNameIsErrValidation(t *testing.T) {
	for _, name := range []string{"", "   ", "\t\n"} {
		_, err := NewService(nil).Resolve(context.Background(), name)
		if !errors.Is(err, ErrValidation) {
			t.Errorf("Resolve(%q): got %v, want ErrValidation", name, err)
		}
	}
}

// searchStore records whether a search reached the store.
type searchStore struct {
	Store
	searched bool
}

func (s *searchStore) Search(_ context.Context, _ string) ([]Tag, error) {
	s.searched = true
	return nil, nil
}

// A search prefix with a NUL names no stored tag: it is refused as invalid
// before the store is asked (Postgres would fault).
func TestSearch_ANULPrefixIsErrValidation(t *testing.T) {
	for _, prefix := range []string{"ha\x00", "\x00"} {
		st := &searchStore{}
		_, err := NewService(st).Search(context.Background(), prefix)
		if !errors.Is(err, ErrValidation) {
			t.Errorf("Search(%q): got %v, want ErrValidation", prefix, err)
		}
		if st.searched {
			t.Errorf("Search(%q) reached the store", prefix)
		}
	}
}

// resolveStore records whether a name reached the store.
type resolveStore struct {
	Store
	reached bool
}

func (s *resolveStore) GetByName(_ context.Context, _ string) (Tag, error) {
	s.reached = true
	return Tag{}, ErrNotFound
}

func (s *resolveStore) Create(_ context.Context, _ string) (Tag, error) {
	s.reached = true
	return Tag{}, nil
}

// A tag name with a NUL names no tag Postgres can hold: it is refused before
// the store is asked, on the ticket route and the admin route alike (both
// call Resolve), instead of faulting in the insert (SQLSTATE 22021).
func TestResolve_ANULNameIsErrValidation(t *testing.T) {
	for _, name := range []string{"ha\x00", "\x00"} {
		st := &resolveStore{}
		_, err := NewService(st).Resolve(context.Background(), name)
		if !errors.Is(err, ErrValidation) {
			t.Errorf("Resolve(%q): got %v, want ErrValidation", name, err)
		}
		if st.reached {
			t.Errorf("Resolve(%q) reached the store", name)
		}
	}
}

// Bytes that are not UTF-8 are not a fault in a search: ToLower writes them as
// U+FFFD, which Postgres holds, and a search answered 200 in 1.2. Only a NUL is
// refused.
func TestSearch_InvalidUTF8StillSearches(t *testing.T) {
	st := &searchStore{}
	if _, err := NewService(st).Search(context.Background(), "\xff"); err != nil {
		t.Fatalf("Search(invalid UTF-8): got %v, want nil", err)
	}
	if !st.searched {
		t.Errorf("Search(invalid UTF-8) did not reach the store")
	}
}
