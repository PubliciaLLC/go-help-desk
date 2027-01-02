package connectionstore_test

import (
	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// The domain package owns the Store and Atomic contracts; this package is the
// PostgreSQL side of them.
var (
	_ connection.Store  = (*connectionstore.Store)(nil)
	_ connection.Atomic = (*connectionstore.Runner)(nil)
)
