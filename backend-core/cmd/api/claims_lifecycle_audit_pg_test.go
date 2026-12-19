package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
)

// claimsUpload posts one PNG attachment as caller and returns the status.
func claimsUpload(t *testing.T, e *pgEnv, ticketPath string, caller database.User) int {
	t.Helper()
	raw, ct := multipartPNG("photo.png")
	req, err := http.NewRequest("POST", e.srv.URL+ticketPath+"/attachments", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	token, err := auth.MakeJWT(caller.ID, caller.TokenVersion, pgEnvJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", ct)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

func claimsAuditActions(t *testing.T, e *pgEnv, ticket Ticket) []string {
	t.Helper()
	rows, err := e.db.Query(`SELECT action FROM audit_logs WHERE ticket_id = $1 ORDER BY created_at, id`, ticket.ID)
	if err != nil {
		t.Fatalf("audit query: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

// TestClaimsLifecycleAndAuditPG walks one ticket through the docs/usage.md
// lifecycle (Open -> Solved -> Client Approved -> Closed, then trash and
// restore) on the real router and Postgres. In each state every lifecycle
// step other than the next one is refused with 409 and leaves the status as
// it was. It also pins which actions write an audit row, a handover request
// as well as its outcome.
func TestClaimsLifecycleAndAuditPG(t *testing.T) {
	e := newPGEnv(t)
	e.cfg.Blobs = blob.NewDirStore(t.TempDir())
	senior := e.user("senior")
	tech := e.user("junior")
	tech2 := e.user("mid")
	client := e.user("client")

	tk := claimsCreateTicket(t, e, client, "Software", "Excel")
	p := "/api/tickets/" + tk.ID.String()
	status := func(want string) {
		t.Helper()
		if got := e.load(tk.ID).Status; got != want {
			t.Fatalf("status = %q, want %q", got, want)
		}
	}
	status(ticketStatusOpen)

	claimsStep(t, e, "PUT", p+"/assign", tech, nil, http.StatusOK)
	claimsStep(t, e, "POST", p+"/comments", client, map[string]any{"content": "hi"}, http.StatusCreated)
	if code := claimsUpload(t, e, p, client); code != http.StatusCreated {
		t.Fatalf("upload: status = %d", code)
	}
	claimsStep(t, e, "PUT", p+"/suspend", tech, nil, http.StatusOK)
	claimsStep(t, e, "PUT", p+"/resume", tech, nil, http.StatusOK)
	claimsStep(t, e, "PUT", p+"/unassign", tech, nil, http.StatusOK)
	claimsStep(t, e, "PUT", p+"/assign", tech, nil, http.StatusOK)
	claimsStep(t, e, "PUT", p+"/force_assign", senior, map[string]any{"assigned_to": tech2.ID}, http.StatusOK)

	var h Handover
	out := claimsStep(t, e, "POST", p+"/handover", tech2, map[string]any{"to_user": tech.ID}, http.StatusCreated)
	if err := json.Unmarshal(out, &h); err != nil {
		t.Fatal(err)
	}
	claimsStep(t, e, "POST", "/api/handovers/"+h.ID.String()+"/respond", tech, map[string]any{"status": handoverStatusRejected}, http.StatusOK)
	out = claimsStep(t, e, "POST", p+"/handover", tech2, map[string]any{"to_user": tech.ID}, http.StatusCreated)
	if err := json.Unmarshal(out, &h); err != nil {
		t.Fatal(err)
	}
	claimsStep(t, e, "POST", "/api/handovers/"+h.ID.String()+"/respond", tech, map[string]any{"status": handoverStatusAccepted}, http.StatusOK)

	// Each lifecycle step is allowed only from the previous one: every other
	// step, sent by the user who could make it, is 409 and changes nothing
	// (the audit list below also shows no row for it).
	resolve := func(want int) { claimsStep(t, e, "PUT", p+"/resolve", tech, nil, want) }
	approve := func(want int) { claimsStep(t, e, "PUT", p+"/client_approve", client, nil, want) }
	closeTk := func(want int) { claimsStep(t, e, "PUT", p+"/close", senior, nil, want) }
	refused := func(state string, steps ...func(int)) {
		t.Helper()
		for _, step := range steps {
			step(http.StatusConflict)
			status(state)
		}
	}

	refused(ticketStatusOpen, approve, closeTk)
	resolve(http.StatusOK)
	status(ticketStatusSolved)
	refused(ticketStatusSolved, resolve, closeTk)
	approve(http.StatusOK)
	status(ticketStatusClientApproved)
	refused(ticketStatusClientApproved, resolve, approve)
	closeTk(http.StatusOK)
	status(ticketStatusClosed)
	refused(ticketStatusClosed, resolve, approve, closeTk)
	claimsStep(t, e, "PUT", p+"/trash", client, nil, http.StatusNoContent)
	claimsStep(t, e, "PUT", p+"/restore", client, nil, http.StatusOK)

	want := []string{
		"TICKET_CREATED",
		"TICKET_ASSIGNED",
		"COMMENT_ADDED",
		"ATTACHMENT_ADDED",
		"TICKET_SUSPENDED",
		"TICKET_RESUMED",
		"TICKET_UNASSIGNED",
		"TICKET_ASSIGNED",
		"TICKET_FORCE_ASSIGNED",
		"TICKET_HANDOVER_REQUESTED",
		"TICKET_HANDOVER_REJECTED",
		"TICKET_HANDOVER_REQUESTED",
		"TICKET_HANDOVER_ACCEPTED",
		"TICKET_RESOLVED",
		"TICKET_CLIENT_APPROVED",
		"TICKET_CLOSED",
		"TICKET_TRASHED",
		"TICKET_RESTORED",
	}
	if got := claimsAuditActions(t, e, tk); !slices.Equal(got, want) {
		t.Fatalf("audit actions:\n got  %v\n want %v", got, want)
	}
}

// TestClaimsAuditHasNoUpdateOrDeleteQuery pins "audit_logs is append-only in
// the application": the generated Querier has no method that updates or
// deletes audit rows (they go only with their ticket, by ON DELETE CASCADE).
func TestClaimsAuditHasNoUpdateOrDeleteQuery(t *testing.T) {
	allowed := []string{"CreateAuditLog", "GetAuditLogsForTicket"}
	q := reflect.TypeFor[database.Querier]()
	found := 0
	for i := range q.NumMethod() {
		name := q.Method(i).Name
		if !strings.Contains(name, "Audit") {
			continue
		}
		found++
		if !slices.Contains(allowed, name) {
			t.Errorf("Querier.%s touches audit_logs; only %v are expected", name, allowed)
		}
	}
	if found != len(allowed) {
		t.Fatalf("found %d audit methods, want %d; the scan is broken", found, len(allowed))
	}
	files, err := filepath.Glob("../../sql/queries/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob queries: %v (%d files)", err, len(files))
	}
	write := regexp.MustCompile(`(?i)(update|delete\s+from)\s+audit_logs`)
	for _, f := range files {
		src, err := os.ReadFile(f) // #nosec G304 -- fixed query directory in tests
		if err != nil {
			t.Fatal(err)
		}
		if m := write.Find(src); m != nil {
			t.Errorf("%s: %q writes to existing audit rows", f, m)
		}
	}
}
