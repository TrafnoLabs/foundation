package catalog

// TenantSeats are the seats a tenant's subscriptions hold for its members
// (forge 79b-1).
type TenantSeats struct {
	// Limited is false for a tenant that never had a subscription holding
	// seats: it takes as many people as it likes.
	Limited bool
	Total   int
	// Paid are those of Total that are no free trial's.
	Paid int
}

// Holds is how many seats a subscription to the item holds.
func (s Sale) Holds(quantity int) int {
	if !s.Members {
		return 0
	}
	each := s.Seats
	if s.Extra || each < 1 {
		each = 1
	}
	return each * max(quantity, 1)
}
