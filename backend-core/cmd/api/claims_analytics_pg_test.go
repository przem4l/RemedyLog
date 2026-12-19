package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

// TestClaimsAnalyticsInProgressPG pins docs/usage.md "Analytics treats assigned
// Open as in progress": the overview counts an assigned Open ticket (also
// a suspended one) as in progress, an unassigned Open ticket as open, the
// three terminal statuses as resolved, and leaves trashed tickets out.
func TestClaimsAnalyticsInProgressPG(t *testing.T) {
	e := newPGEnv(t)
	senior := e.user("senior")
	tech := e.user("junior")
	client := e.user("client")

	e.ticket(ticketSpec{owner: client.ID})
	e.ticket(ticketSpec{owner: client.ID, assignee: tech.ID})
	e.ticket(ticketSpec{owner: client.ID, assignee: tech.ID, suspended: true})
	e.ticket(ticketSpec{owner: client.ID, assignee: tech.ID, status: ticketStatusSolved})
	e.ticket(ticketSpec{owner: client.ID, assignee: tech.ID, status: ticketStatusClientApproved})
	e.ticket(ticketSpec{owner: client.ID, assignee: tech.ID, status: ticketStatusClosed})
	e.ticket(ticketSpec{owner: client.ID, assignee: tech.ID, trashed: true})

	out := claimsStep(t, e, "GET", "/api/analytics/overview", senior, nil, http.StatusOK)
	var got struct {
		Total      int64 `json:"total_tickets"`
		Open       int64 `json:"open_tickets"`
		Resolved   int64 `json:"resolved_tickets"`
		InProgress int64 `json:"in_progress_tickets"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode overview: %v; %s", err, out)
	}
	if got.Total != 6 || got.Open != 1 || got.InProgress != 2 || got.Resolved != 3 {
		t.Fatalf("overview = %+v, want total 6, open 1, in progress 2, resolved 3", got)
	}
}
