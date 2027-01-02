package server

import (
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// ActorOfViewerForTest is actorOfViewer, for the table test that pins it while it
// exists. The view helpers move onto the viewer and the adapter is deleted with
// them; this file and TestActorOfViewer_UntilTheViewHelpersTakeTheViewer go with it.
func ActorOfViewerForTest(v viewer.Viewer) *authmw.Actor { return actorOfViewer(v) }
