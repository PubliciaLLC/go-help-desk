package user_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// EndRestrictedSessions is the fake's answer for the interface: the rules are
// the store's (userstore.EndRestrictedSessions), and the service tests here ask
// nothing of them.
func (f *fakeUserStore) EndRestrictedSessions(_ context.Context, _ uuid.UUID, _ string, _ bool) (user.EndUnverifiedResult, error) {
	return user.EndUnverifiedResult{}, nil
}
