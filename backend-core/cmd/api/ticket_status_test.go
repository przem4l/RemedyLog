package main

import "testing"

func TestIsTerminalTicketStatus(t *testing.T) {
	cases := map[string]bool{
		ticketStatusOpen:           false,
		ticketStatusSolved:         true,
		ticketStatusClientApproved: true,
		ticketStatusClosed:         true,
		"":                         false,
		"closed":                   false,
	}
	for status, want := range cases {
		if got := isTerminalTicketStatus(status); got != want {
			t.Errorf("isTerminalTicketStatus(%q) = %v, want %v", status, got, want)
		}
	}
}
