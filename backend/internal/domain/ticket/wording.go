package ticket

import "errors"

// ForbiddenMessage is what a caller is told for a refusal that has no words of
// its own.
const ForbiddenMessage = "you do not have permission to perform this action"

// sharedWording is what REST and MCP both say for an error, where they say the
// same thing. A door with words of its own for an error keeps them in the door.
var sharedWording = []struct {
	Err  error
	Text string
}{
	{ErrForbidden, ForbiddenMessage},
	{ErrListTimeout, ErrListTimeout.Error()},
	{ErrFollowUpExists, "this ticket already has a follow-up"},
	{ErrReopenWindowClosed, ErrReopenWindowClosed.Error()},
	// The caller must look before repeating, or a retry files the ticket, the
	// reply or the copy twice.
	{ErrCommitUnknown, "the change may have been saved; check before trying again"},
}

// SharedWording is the words for err, and false when the two doors have none
// in common for it.
func SharedWording(err error) (string, bool) {
	for _, w := range sharedWording {
		if errors.Is(err, w.Err) {
			return w.Text, true
		}
	}
	return "", false
}

// SharedWordingErrors lists the errors with shared words, for the tests of the
// two doors.
func SharedWordingErrors() []error {
	out := make([]error, len(sharedWording))
	for i, w := range sharedWording {
		out[i] = w.Err
	}
	return out
}
