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

// A search prefix with a NUL, or bytes that are not UTF-8, names no stored tag:
// it is refused as invalid before the store is asked (Postgres would fault).
func TestSearch_ANULPrefixIsErrValidation(t *testing.T) {
	for _, prefix := range []string{"ha\x00", "\xff"} {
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
