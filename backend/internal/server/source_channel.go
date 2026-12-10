package server

import (
	"encoding/json"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// restCreateChannel works out how a create arrived (#130) for the one caller
// that has no viewer to ask ShapeCreate: the guest form (a is nil). The rule
// and its words are ticket.ChannelFor's, which ShapeCreate applies to every
// signed-in create. sent is the raw "source_channel" member of the body, nil
// when the request did not send one; the message is returned for the 400.
func restCreateChannel(a *authmw.Actor, sent json.RawMessage, onBehalf bool) (ch ticket.SourceChannel, refusal string) {
	via := viewer.ViaWeb
	if a == nil {
		via = viewer.ViaGuest
	}
	ch, err := ticket.ChannelFor(a == nil, a != nil && a.Machine, via, sent, onBehalf)
	if err != nil {
		return "", err.Error()
	}
	return ch, ""
}
