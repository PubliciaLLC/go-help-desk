package admin

import (
	"context"
	"fmt"
)

type prefetchKey struct{}

// prefetched is what Prefetch read, for the Service that read it.
type prefetched struct {
	svc  *Service
	vals map[string][]byte // every key asked for; a key with no row maps to nil
}

// Prefetch reads keys in one statement and returns a context under which this
// Service's readers answer those keys from that read. It is for a read-only
// request that asks for several settings through different readers: each
// reader keeps its own default and its own handling of a damaged value.
//
// The answers are as old as this call, so do not use the context after writing
// a setting.
//
// When the batch read fails, or the store cannot batch, ctx comes back as it
// was and every reader reads for itself, so each fails (and logs) as it would
// have without this.
func (s *Service) Prefetch(ctx context.Context, keys ...string) context.Context {
	mg, ok := s.store.(ManyGetter)
	if !ok {
		return ctx
	}
	got, err := mg.GetMany(ctx, keys)
	if err != nil {
		return ctx
	}
	vals := make(map[string][]byte, len(keys))
	for _, k := range keys {
		vals[k] = got[k]
	}
	return context.WithValue(ctx, prefetchKey{}, prefetched{svc: s, vals: vals})
}

// get is the store's Get, answered from a Prefetch when it covered key.
func (s *Service) get(ctx context.Context, key string) ([]byte, error) {
	if p, ok := ctx.Value(prefetchKey{}).(prefetched); ok && p.svc == s {
		if raw, asked := p.vals[key]; asked {
			if raw == nil {
				return nil, fmt.Errorf("getting setting %q: %w", key, ErrSettingNotFound)
			}
			return raw, nil
		}
	}
	return s.store.Get(ctx, key)
}
