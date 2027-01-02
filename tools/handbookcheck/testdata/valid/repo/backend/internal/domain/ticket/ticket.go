package ticket

// Status is a ticket state.
type Status string

// StatusNew is the first state.
const StatusNew Status = "new"

// DefaultLimit caps a page.
var DefaultLimit = 10

// Service holds ticket behaviour.
type Service struct{}

// Close closes a ticket.
func (s *Service) Close(id int) error {
	return nil
}

func helper() {}
