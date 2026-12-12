package main

// Ticket statuses as stored in tickets.status.
const (
	ticketStatusOpen           = "Open"
	ticketStatusSolved         = "Solved"
	ticketStatusClientApproved = "Client Approved"
	ticketStatusClosed         = "Closed"
)

// Ticket priorities as stored in tickets.priority and sla_settings.priority_level.
const (
	ticketPriorityLow      = "Low"
	ticketPriorityMedium   = "Medium"
	ticketPriorityHigh     = "High"
	ticketPriorityCritical = "Critical"
)

// Handover statuses as stored in ticket_handovers.status.
const (
	handoverStatusPending   = "Pending"
	handoverStatusAccepted  = "Accepted"
	handoverStatusRejected  = "Rejected"
	handoverStatusCancelled = "Cancelled"
)

// isTerminalTicketStatus reports whether a ticket no longer counts as active
// work: Solved, Client Approved, or Closed.
func isTerminalTicketStatus(status string) bool {
	switch status {
	case ticketStatusSolved, ticketStatusClientApproved, ticketStatusClosed:
		return true
	default:
		return false
	}
}
