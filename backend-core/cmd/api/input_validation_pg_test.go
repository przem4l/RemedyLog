package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/sla"
	"golang.org/x/crypto/bcrypt"
)

// raw sends body as is (no JSON encoding) and returns status and body.
// caller may be the zero User for public routes.
func (e *pgEnv) raw(method, path string, caller database.User, contentType string, body []byte) (int, []byte) {
	e.t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	if caller.ID != uuid.Nil {
		token, err := auth.MakeJWT(caller.ID, caller.TokenVersion, pgEnvJWTSecret, time.Hour)
		if err != nil {
			e.t.Fatalf("jwt: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

func (e *pgEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func (e *pgEnv) str(query string, args ...any) *string {
	e.t.Helper()
	var s *string
	if err := e.db.QueryRow(query, args...).Scan(&s); err != nil {
		e.t.Fatalf("query %q: %v", query, err)
	}
	return s
}

// userWithPassword inserts a user with a real bcrypt hash of password.
func (e *pgEnv) userWithPassword(email, password, role string) database.User {
	e.t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		e.t.Fatalf("hash: %v", err)
	}
	id := uuid.New()
	if _, err := e.db.Exec(`INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change)
		VALUES ($1, NOW(), NOW(), $2, $3, $4, FALSE)`, id, email, string(hash), role); err != nil {
		e.t.Fatalf("insert user: %v", err)
	}
	u, err := e.q.GetUserById(context.Background(), id)
	if err != nil {
		e.t.Fatalf("load user: %v", err)
	}
	return u
}

func errorMessage(body []byte) string {
	var out struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &out)
	return out.Error
}

// validationCase is one request with its expected status, error message
// substring (when wantErr is set), and a check run afterwards (typically
// "nothing was written").
type validationCase struct {
	name    string
	send    func() (int, []byte)
	want    int
	wantErr string
	check   func(t *testing.T)
	// unchanged, when set, counts rows that a rejected request must not
	// change; it is read right before and after send.
	unchanged func() int
}

func runValidationCases(t *testing.T, cases []validationCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := 0
			if tc.unchanged != nil {
				before = tc.unchanged()
			}
			code, body := tc.send()
			if tc.unchanged != nil {
				if after := tc.unchanged(); after != before {
					t.Errorf("row count changed from %d to %d (rejected request wrote)", before, after)
				}
			}
			if code != tc.want {
				t.Fatalf("status = %d, want %d; body %s", code, tc.want, body)
			}
			if tc.wantErr != "" && !strings.Contains(errorMessage(body), tc.wantErr) {
				t.Fatalf("error = %q, want it to contain %q", errorMessage(body), tc.wantErr)
			}
			if tc.check != nil {
				tc.check(t)
			}
		})
	}
}

// polish returns n runes of a two-byte letter, so byte length is 2n.
func polish(n int) string { return strings.Repeat("ż", n) }

// TestInputValidationPG pins backend validation of JSON inputs on the real
// router and Postgres: lengths in runes, required-after-trim, NUL bytes
// (Postgres rejects 0x00 in text, so they used to surface as 500), ranges,
// enums, and email normalization. Rejected writes leave no row behind.
func TestInputValidationPG(t *testing.T) {
	e := newPGEnv(t)
	for _, role := range []string{"junior", "mid", "senior", "admin"} {
		e.setCap(role, 1000)
	}
	client := e.user("client")
	junior := e.user("junior")
	junior2 := e.user("junior")
	senior := e.user("senior")
	admin := e.user("admin")

	ticketsBy := func(owner uuid.UUID) func() int {
		return func() int { return e.count(`SELECT COUNT(*) FROM tickets WHERE user_id = $1`, owner) }
	}
	ownTickets := ticketsBy(client.ID)
	createTicket := func(body map[string]any) func() (int, []byte) {
		return func() (int, []byte) { return e.do(http.MethodPost, "/api/tickets", client, body) }
	}
	ticketBody := func(title, description string) map[string]any {
		return map[string]any{"title": title, "description": description, "category": "Hardware"}
	}

	t.Run("ticket create", func(t *testing.T) {
		runValidationCases(t, []validationCase{
			{name: "polish title of 255 runes is accepted", send: createTicket(ticketBody(polish(255), "desc")), want: http.StatusCreated,
				check: func(t *testing.T) {
					if n := e.count(`SELECT COUNT(*) FROM tickets WHERE title = $1`, polish(255)); n != 1 {
						t.Fatalf("stored titles = %d, want 1", n)
					}
				}},
			{name: "title of 256 runes", send: createTicket(ticketBody(polish(256), "desc")), want: http.StatusBadRequest, wantErr: "Title is too long", unchanged: ownTickets},
			{name: "polish description of 10000 runes is accepted", send: createTicket(ticketBody("desc limit", polish(10000))), want: http.StatusCreated},
			{name: "description of 10001 runes", send: createTicket(ticketBody("x", polish(10001))), want: http.StatusBadRequest, wantErr: "Description is too long", unchanged: ownTickets},
			{name: "whitespace-only title", send: createTicket(ticketBody(" \t\n ", "desc")), want: http.StatusBadRequest, wantErr: "required", unchanged: ownTickets},
			{name: "whitespace-only description", send: createTicket(ticketBody("title", "   \n")), want: http.StatusBadRequest, wantErr: "required", unchanged: ownTickets},
			{name: "NUL in title", send: createTicket(ticketBody("a\x00b", "desc")), want: http.StatusBadRequest, wantErr: "Title", unchanged: ownTickets},
			{name: "NUL in description", send: createTicket(ticketBody("title", "a\x00b")), want: http.StatusBadRequest, wantErr: "Description", unchanged: ownTickets},
			{name: "title is stored trimmed", send: createTicket(ticketBody("  Trimmed printer  ", "desc")), want: http.StatusCreated,
				check: func(t *testing.T) {
					if n := e.count(`SELECT COUNT(*) FROM tickets WHERE title = 'Trimmed printer'`); n != 1 {
						t.Fatalf("trimmed titles = %d, want 1", n)
					}
				}},
			{name: "trailing JSON object", send: func() (int, []byte) {
				return e.raw(http.MethodPost, "/api/tickets", client, "application/json",
					[]byte(`{"title":"t","description":"d","category":"Hardware"} {"user_id":"`+admin.ID.String()+`"}`))
			}, want: http.StatusBadRequest, unchanged: ownTickets},
			{name: "trailing garbage", send: func() (int, []byte) {
				return e.raw(http.MethodPost, "/api/tickets", client, "application/json",
					[]byte(`{"title":"t","description":"d","category":"Hardware"} garbage`))
			}, want: http.StatusBadRequest, unchanged: ownTickets},
		})
	})

	t.Run("comments", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: client.ID})
		path := "/api/tickets/" + tk.ID.String() + "/comments"
		comments := func() int { return e.count(`SELECT COUNT(*) FROM ticket_comments WHERE ticket_id = $1`, tk.ID) }
		post := func(content string) func() (int, []byte) {
			return func() (int, []byte) { return e.do(http.MethodPost, path, client, map[string]any{"content": content}) }
		}
		runValidationCases(t, []validationCase{
			{name: "polish comment of 5000 runes is accepted", send: post(polish(5000)), want: http.StatusCreated},
			{name: "comment of 5001 runes", send: post(polish(5001)), want: http.StatusBadRequest, wantErr: "too long", unchanged: comments},
			{name: "whitespace-only comment", send: post(" \n\t "), want: http.StatusBadRequest, wantErr: "empty", unchanged: comments},
			{name: "NUL in comment", send: post("hi\x00there"), want: http.StatusBadRequest, wantErr: "invalid characters", unchanged: comments},
			{name: "trailing object with extra field", send: func() (int, []byte) {
				return e.raw(http.MethodPost, path, client, "application/json", []byte(`{"content":"x"} {"role":"admin"}`))
			}, want: http.StatusBadRequest, unchanged: comments},
		})
	})

	t.Run("handover create", func(t *testing.T) {
		handovers := func(ticketID uuid.UUID) int {
			return e.count(`SELECT COUNT(*) FROM ticket_handovers WHERE ticket_id = $1`, ticketID)
		}
		send := func(body map[string]any) (func() (int, []byte), func(t *testing.T)) {
			tk := e.ticket(ticketSpec{owner: client.ID, assignee: junior.ID})
			return func() (int, []byte) {
					return e.do(http.MethodPost, "/api/tickets/"+tk.ID.String()+"/handover", junior, body)
				}, func(t *testing.T) {
					if n := handovers(tk.ID); n != 0 {
						t.Fatalf("handovers = %d, want 0", n)
					}
				}
		}
		missing, missingCheck := send(map[string]any{"reason": "x"})
		self, selfCheck := send(map[string]any{"to_user": junior.ID, "reason": "x"})
		nul, nulCheck := send(map[string]any{"to_user": junior2.ID, "reason": "a\x00b"})
		long, longCheck := send(map[string]any{"to_user": junior2.ID, "reason": polish(1001)})
		runValidationCases(t, []validationCase{
			{name: "to_user missing", send: missing, want: http.StatusBadRequest, wantErr: "to_user is required", check: missingCheck},
			{name: "handover to yourself", send: self, want: http.StatusBadRequest, wantErr: "yourself", check: selfCheck},
			{name: "NUL in reason", send: nul, want: http.StatusBadRequest, wantErr: "Reason", check: nulCheck},
			{name: "reason of 1001 runes", send: long, want: http.StatusBadRequest, wantErr: "Reason is too long", check: longCheck},
		})

		t.Run("reason is trimmed and blank becomes NULL", func(t *testing.T) {
			for _, tc := range []struct {
				reason string
				want   *string
			}{
				{reason: "   \n ", want: nil},
				{reason: "  on leave  ", want: ptr("on leave")},
				{reason: polish(1000), want: ptr(polish(1000))},
			} {
				tk := e.ticket(ticketSpec{owner: client.ID, assignee: junior.ID})
				code, body := e.do(http.MethodPost, "/api/tickets/"+tk.ID.String()+"/handover", junior, map[string]any{"to_user": junior2.ID, "reason": tc.reason})
				if code != http.StatusCreated {
					t.Fatalf("reason %q: status %d body %s", tc.reason, code, body)
				}
				got := e.str(`SELECT reason FROM ticket_handovers WHERE ticket_id = $1`, tk.ID)
				if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
					t.Fatalf("stored reason = %v, want %v", deref(got), deref(tc.want))
				}
			}
		})
	})

	t.Run("required ids", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: client.ID})
		pending := e.ticket(ticketSpec{owner: client.ID, assignee: junior.ID})
		h := e.handover(pending.ID, junior.ID, junior2.ID)
		runValidationCases(t, []validationCase{
			{name: "force-assign without assigned_to", send: func() (int, []byte) {
				return e.do(http.MethodPut, "/api/tickets/"+tk.ID.String()+"/force_assign", senior, map[string]any{})
			}, want: http.StatusBadRequest, wantErr: "assigned_to is required", check: func(t *testing.T) {
				if e.load(tk.ID).AssignedTo.Valid {
					t.Fatal("ticket was assigned")
				}
			}},
			{name: "admin reassign to the nil UUID", send: func() (int, []byte) {
				return e.do(http.MethodPut, "/api/handovers/"+h.ID.String()+"/admin_resolve", senior, map[string]any{"action": "reassign", "target_user_id": uuid.Nil})
			}, want: http.StatusBadRequest, wantErr: "target_user_id is required", check: func(t *testing.T) {
				if s := e.handoverStatus(h.ID); s != handoverStatusPending {
					t.Fatalf("handover status = %s", s)
				}
			}},
		})
	})

	t.Run("body is read after the access checks", func(t *testing.T) {
		malformed := []byte(`{"to_user":`)
		send := func(method, path string, caller database.User) func() (int, []byte) {
			return func() (int, []byte) { return e.raw(method, path, caller, "application/json", malformed) }
		}
		hidden := e.ticket(ticketSpec{owner: client.ID, assignee: junior2.ID, trashed: true})
		notMine := e.ticket(ticketSpec{owner: client.ID, assignee: junior2.ID})
		pending := e.ticket(ticketSpec{owner: client.ID, assignee: junior2.ID})
		foreign := e.handover(pending.ID, junior2.ID, senior.ID)
		resolved := e.ticket(ticketSpec{owner: client.ID, assignee: junior2.ID})
		settled := e.handover(resolved.ID, junior2.ID, junior.ID)
		if _, err := e.db.Exec(`UPDATE ticket_handovers SET status = 'Rejected' WHERE id = $1`, settled.ID); err != nil {
			t.Fatalf("settle handover: %v", err)
		}
		missing := uuid.NewString()
		runValidationCases(t, []validationCase{
			{name: "handover create on an invisible ticket", send: send(http.MethodPost, "/api/tickets/"+hidden.ID.String()+"/handover", junior), want: http.StatusNotFound},
			{name: "handover create on another's ticket", send: send(http.MethodPost, "/api/tickets/"+notMine.ID.String()+"/handover", junior), want: http.StatusForbidden},
			{name: "force-assign on a missing ticket", send: send(http.MethodPut, "/api/tickets/"+missing+"/force_assign", senior), want: http.StatusNotFound},
			{name: "respond to a handover addressed to someone else", send: send(http.MethodPost, "/api/handovers/"+foreign.ID.String()+"/respond", junior), want: http.StatusNotFound},
			{name: "respond to a settled handover", send: send(http.MethodPost, "/api/handovers/"+settled.ID.String()+"/respond", junior), want: http.StatusConflict},
			{name: "admin resolve of a missing handover", send: send(http.MethodPut, "/api/handovers/"+missing+"/admin_resolve", senior), want: http.StatusNotFound},
			{name: "admin resolve of a settled handover", send: send(http.MethodPut, "/api/handovers/"+settled.ID.String()+"/admin_resolve", senior), want: http.StatusConflict},
			{name: "malformed body on a visible ticket is still 400", send: send(http.MethodPut, "/api/tickets/"+notMine.ID.String()+"/force_assign", senior), want: http.StatusBadRequest},
		})
	})

	t.Run("routing rules", func(t *testing.T) {
		rules := func() int { return e.count(`SELECT COUNT(*) FROM routing_rules`) }
		post := func(body map[string]any) func() (int, []byte) {
			return func() (int, []byte) { return e.do(http.MethodPost, "/api/routing-rules", senior, body) }
		}
		runValidationCases(t, []validationCase{
			{name: "assigned_to missing", send: post(map[string]any{"category": "Hardware"}), want: http.StatusBadRequest, wantErr: "assigned_to is required", unchanged: rules},
			{name: "unknown category", send: post(map[string]any{"category": "Bogus", "assigned_to": junior.ID}), want: http.StatusBadRequest, wantErr: "Unknown category", unchanged: rules},
			{name: "category over 100 characters", send: post(map[string]any{"category": strings.Repeat("H", 101), "assigned_to": junior.ID}), want: http.StatusBadRequest, wantErr: "Unknown category", unchanged: rules},
			{name: "NUL in category", send: post(map[string]any{"category": "Hard\x00ware", "assigned_to": junior.ID}), want: http.StatusBadRequest, unchanged: rules},
			{name: "subcategory of another category", send: post(map[string]any{"category": "Hardware", "subcategory": "VPN", "assigned_to": junior.ID}), want: http.StatusBadRequest, wantErr: "Unknown category", unchanged: rules},
			{name: "subcategory is trimmed", send: post(map[string]any{"category": "Network", "subcategory": "  VPN ", "assigned_to": junior.ID}), want: http.StatusCreated, check: func(t *testing.T) {
				if n := e.count(`SELECT COUNT(*) FROM routing_rules WHERE category = 'Network' AND subcategory = 'VPN'`); n != 1 {
					t.Fatalf("trimmed rules = %d, want 1", n)
				}
			}},
			{name: "duplicate rule", send: post(map[string]any{"category": "Network", "subcategory": "VPN", "assigned_to": junior2.ID}), want: http.StatusConflict, unchanged: rules},
		})
	})

	t.Run("users create", func(t *testing.T) {
		const goodPassword = "Str0ng!pass"
		users := func() int { return e.count(`SELECT COUNT(*) FROM users`) }
		create := func(email, password string) func() (int, []byte) {
			return func() (int, []byte) {
				return e.do(http.MethodPost, "/api/users", admin, map[string]any{"email": email, "password": password, "role": "client"})
			}
		}
		e.userWithPassword("Legacy.Mixed@Example.com", goodPassword, "client")
		runValidationCases(t, []validationCase{
			{name: "NUL in email", send: create("a\x00b@example.com", goodPassword), want: http.StatusBadRequest, wantErr: "Invalid email", unchanged: users},
			{name: "email over 254 bytes", send: create(strings.Repeat("a", 250)+"@example.com", goodPassword), want: http.StatusBadRequest, wantErr: "Invalid email", unchanged: users},
			{name: "display name form", send: create("Ada <ada@example.com>", goodPassword), want: http.StatusBadRequest, wantErr: "Invalid email", unchanged: users},
			{name: "angle brackets", send: create("<ada@example.com>", goodPassword), want: http.StatusBadRequest, wantErr: "Invalid email", unchanged: users},
			{name: "two at signs", send: create("a@b@example.com", goodPassword), want: http.StatusBadRequest, wantErr: "Invalid email", unchanged: users},
			{name: "password over 72 bytes", send: create("long-pass@example.com", "Aa1!"+strings.Repeat("x", 69)), want: http.StatusBadRequest, wantErr: "at most 72 bytes", unchanged: users},
			{name: "email is trimmed and lowercased", send: create("  Mixed.Case@Example.COM ", goodPassword), want: http.StatusCreated, check: func(t *testing.T) {
				if n := e.count(`SELECT COUNT(*) FROM users WHERE email = 'mixed.case@example.com'`); n != 1 {
					t.Fatalf("normalized emails = %d, want 1", n)
				}
			}},
			{name: "duplicate differing only by case", send: create("MIXED.case@example.com", goodPassword), want: http.StatusConflict, unchanged: users},
			{name: "duplicate of a legacy mixed-case row", send: create("legacy.mixed@example.com", goodPassword), want: http.StatusConflict, unchanged: users},
		})
	})

	t.Run("auth email and password input", func(t *testing.T) {
		const pw = "Str0ng!pass"
		known := e.userWithPassword("known.user@example.com", pw, "client")
		changer := e.userWithPassword("changer@example.com", pw, "client")
		public := func(path string, body map[string]any) func() (int, []byte) {
			return func() (int, []byte) {
				b, _ := json.Marshal(body)
				return e.raw(http.MethodPost, path, database.User{}, "application/json", b)
			}
		}
		longEmail := strings.Repeat("a", 5000) + "@example.com"
		tooLongPassword := "Aa1!" + strings.Repeat("x", 69)
		sessions := func(id uuid.UUID) func(t *testing.T) {
			return func(t *testing.T) {
				if n := e.count(`SELECT COUNT(*) FROM refresh_tokens WHERE user_id = $1`, id); n != 0 {
					t.Fatalf("refresh tokens = %d, want 0", n)
				}
			}
		}
		runValidationCases(t, []validationCase{
			{name: "login with NUL in email answers like an unknown email", send: public("/api/login", map[string]any{"email": "known.user@example.com\x00", "password": pw}), want: http.StatusUnauthorized, wantErr: "Incorrect email or password"},
			{name: "login with an over-long email answers like an unknown email", send: public("/api/login", map[string]any{"email": longEmail, "password": pw}), want: http.StatusUnauthorized, wantErr: "Incorrect email or password"},
			{name: "login trims and ignores email case", send: public("/api/login", map[string]any{"email": "  Known.User@EXAMPLE.com ", "password": pw}), want: http.StatusOK},
			{name: "change-password with NUL in email", send: public("/api/users/change-password", map[string]any{"email": "a\x00@example.com", "old_password": pw, "new_password": pw + "2"}), want: http.StatusUnauthorized, wantErr: "Incorrect email or password"},
			{name: "change-password with a new password over 72 bytes", send: public("/api/users/change-password", map[string]any{"email": "changer@example.com", "old_password": pw, "new_password": tooLongPassword}), want: http.StatusBadRequest, wantErr: "at most 72 bytes", check: sessions(changer.ID)},
			{name: "forgot with NUL in email is the generic 200", send: public("/api/users/forgot-password", map[string]any{"email": "a\x00@example.com"}), want: http.StatusOK},
			{name: "forgot with an over-long email is the generic 200", send: public("/api/users/forgot-password", map[string]any{"email": longEmail}), want: http.StatusOK},
			{name: "reset with a new password over 72 bytes", send: public("/api/users/reset-password", map[string]any{"token": "whatever", "new_password": tooLongPassword}), want: http.StatusBadRequest, wantErr: "at most 72 bytes"},
		})
		_ = known
	})

	t.Run("numeric ranges", func(t *testing.T) {
		defer e.setCap("junior", 1000)
		limitOf := func(role string) int {
			return e.count(`SELECT max_concurrent_tickets FROM role_settings WHERE role_name = $1`, role)
		}
		hoursOf := func(p string) int {
			return e.count(`SELECT deadline_hours FROM sla_settings WHERE priority_level = $1`, p)
		}
		criticalBefore := hoursOf(ticketPriorityCritical)
		defer func() {
			_, _ = e.db.Exec(`UPDATE sla_settings SET deadline_hours = $1 WHERE priority_level = $2`, criticalBefore, ticketPriorityCritical)
		}()
		unchangedHours := func(t *testing.T) {
			if h := hoursOf(ticketPriorityCritical); h != criticalBefore {
				t.Fatalf("critical hours = %d, want %d", h, criticalBefore)
			}
		}
		runValidationCases(t, []validationCase{
			{name: "SLA hours above 8760", send: func() (int, []byte) {
				return e.do(http.MethodPut, "/api/sla/Critical", senior, map[string]any{"deadline_hours": 8761})
			}, want: http.StatusBadRequest, wantErr: "8760", check: unchangedHours},
			{name: "SLA hours at int32 max", send: func() (int, []byte) {
				return e.do(http.MethodPut, "/api/sla/Critical", senior, map[string]any{"deadline_hours": 2147483647})
			}, want: http.StatusBadRequest, check: unchangedHours},
			{name: "SLA hours of 8760 are accepted", send: func() (int, []byte) {
				return e.do(http.MethodPut, "/api/sla/Critical", senior, map[string]any{"deadline_hours": 8760})
			}, want: http.StatusOK},
			{name: "role limit above 1000", send: func() (int, []byte) {
				return e.do(http.MethodPut, "/api/role-limits/junior", admin, map[string]any{"limit": 1001})
			}, want: http.StatusBadRequest, wantErr: "1000", check: func(t *testing.T) {
				if l := limitOf("junior"); l != 1000 {
					t.Fatalf("junior limit = %d, want 1000", l)
				}
			}},
			{name: "role limit of 1000 is accepted", send: func() (int, []byte) {
				return e.do(http.MethodPut, "/api/role-limits/junior", admin, map[string]any{"limit": 1000})
			}, want: http.StatusOK},
			{name: "SLA priority without a row", send: func() (int, []byte) {
				lowBefore := hoursOf(ticketPriorityLow)
				if _, err := e.db.Exec(`DELETE FROM sla_settings WHERE priority_level = $1`, ticketPriorityLow); err != nil {
					t.Fatalf("delete Low row: %v", err)
				}
				defer func() {
					if _, err := e.db.Exec(`INSERT INTO sla_settings (priority_level, deadline_hours) VALUES ($1, $2)`, ticketPriorityLow, lowBefore); err != nil {
						t.Fatalf("restore Low row: %v", err)
					}
				}()
				return e.do(http.MethodPut, "/api/sla/Low", senior, map[string]any{"deadline_hours": 24})
			}, want: http.StatusNotFound, wantErr: "No SLA setting exists for priority Low"},
			{name: "role without a limit row", send: func() (int, []byte) {
				return e.do(http.MethodPut, "/api/role-limits/client", admin, map[string]any{"limit": 5})
			}, want: http.StatusNotFound, wantErr: "client"},
		})
	})

	t.Run("settings", func(t *testing.T) {
		valueOf := func(key string) string {
			return *e.str(`SELECT value FROM global_settings WHERE key = $1`, key)
		}
		put := func(key, value string) func() (int, []byte) {
			return func() (int, []byte) {
				return e.do(http.MethodPut, "/api/settings/"+key, senior, map[string]any{"value": value})
			}
		}
		uploadBefore := valueOf(settingMaxUploadSizeBytes)
		defer func() {
			_, _ = e.db.Exec(`UPDATE global_settings SET value = $1 WHERE key = $2`, uploadBefore, settingMaxUploadSizeBytes)
		}()
		// unchangedSetting asserts that key still holds the value it had
		// before the case ran.
		unchangedSetting := func(key string) func(t *testing.T) {
			before := valueOf(key)
			return func(t *testing.T) {
				if v := valueOf(key); v != before {
					t.Fatalf("stored %q, want %q", v, before)
				}
			}
		}
		runValidationCases(t, []validationCase{
			{name: "timezone Local", send: put(sla.SettingTimezone, "Local"), want: http.StatusBadRequest, wantErr: sla.SettingTimezone, check: unchangedSetting(sla.SettingTimezone)},
			{name: "timezone local in lower case", send: put(sla.SettingTimezone, "local"), want: http.StatusBadRequest, check: unchangedSetting(sla.SettingTimezone)},
			{name: "timezone with a doubled slash", send: put(sla.SettingTimezone, "Europe//Warsaw"), want: http.StatusBadRequest, wantErr: sla.SettingTimezone, check: unchangedSetting(sla.SettingTimezone)},
			{name: "line feed in business days", send: put(sla.SettingDays, "1,\n2"), want: http.StatusBadRequest, wantErr: "invalid characters", check: unchangedSetting(sla.SettingDays)},
			{name: "business days over 255 characters", send: put(sla.SettingDays, strings.Repeat("1,", 130)+"1"), want: http.StatusBadRequest, wantErr: "too long", check: unchangedSetting(sla.SettingDays)},
		})
		runValidationCases(t, []validationCase{
			{name: "upload limit above 10 MiB", send: put(settingMaxUploadSizeBytes, "10485761"), want: http.StatusBadRequest, wantErr: "10485760", check: func(t *testing.T) {
				if v := valueOf(settingMaxUploadSizeBytes); v != uploadBefore {
					t.Fatalf("stored %q, want %q", v, uploadBefore)
				}
			}},
			{name: "upload limit is stored trimmed", send: put(settingMaxUploadSizeBytes, " 2048 "), want: http.StatusOK, check: func(t *testing.T) {
				if v := valueOf(settingMaxUploadSizeBytes); v != "2048" {
					t.Fatalf("stored %q, want 2048", v)
				}
			}},
			{name: "timezone is stored trimmed", send: put(sla.SettingTimezone, " Europe/Warsaw "), want: http.StatusOK, check: func(t *testing.T) {
				if v := valueOf(sla.SettingTimezone); v != "Europe/Warsaw" {
					t.Fatalf("stored %q", v)
				}
			}},
			{name: "NUL in a setting value", send: put(sla.SettingTimezone, "Europe/Warsaw\x00"), want: http.StatusBadRequest},
		})

		// Go loads zones from the API image's tzdata (Alpine, with legacy
		// links); analytics runs AT TIME ZONE in Postgres, whose Debian
		// image has no US/Eastern and treats CET as a fixed-offset
		// abbreviation. A name must be known to both.
		t.Run("timezone unknown to Postgres", func(t *testing.T) {
			defer func() {
				_, _ = e.db.Exec(`UPDATE global_settings SET value = 'Europe/Warsaw' WHERE key = $1`, sla.SettingTimezone)
			}()
			for _, zone := range []string{"US/Eastern", "CET"} {
				if _, err := time.LoadLocation(zone); err != nil {
					t.Skipf("host tzdata lacks %s, so Go rejects it before Postgres is asked: %v", zone, err)
				}
				if n := e.count(`SELECT COUNT(*) FROM pg_timezone_names WHERE name = $1`, zone); n != 0 {
					t.Fatalf("test image lists %s in pg_timezone_names; expected postgres:15.18 without tzdata-legacy", zone)
				}
			}
			runValidationCases(t, []validationCase{
				{name: "US/Eastern", send: put(sla.SettingTimezone, "US/Eastern"), want: http.StatusBadRequest, wantErr: sla.SettingTimezone, check: unchangedSetting(sla.SettingTimezone)},
				{name: "CET", send: put(sla.SettingTimezone, "CET"), want: http.StatusBadRequest, wantErr: sla.SettingTimezone, check: unchangedSetting(sla.SettingTimezone)},
			})
			for _, zone := range []string{"America/New_York", "UTC", "America/Havana", "Europe/Warsaw"} {
				zone := zone
				runValidationCases(t, []validationCase{
					{name: zone, send: put(sla.SettingTimezone, zone), want: http.StatusOK, check: func(t *testing.T) {
						if v := valueOf(sla.SettingTimezone); v != zone {
							t.Fatalf("stored %q, want %q", v, zone)
						}
					}},
				})
			}
		})
	})

	t.Run("stored legacy timezone", func(t *testing.T) {
		// A row written before validation may hold a name Go resolves but
		// Postgres AT TIME ZONE does not know ("Local" is the server zone,
		// "Europe//Warsaw" is not canonical). Analytics falls back to the
		// default zone; business hours fail closed.
		tzBefore := *e.str(`SELECT value FROM global_settings WHERE key = $1`, sla.SettingTimezone)
		defer func() {
			_, _ = e.db.Exec(`UPDATE global_settings SET value = $1 WHERE key = $2`, tzBefore, sla.SettingTimezone)
		}()
		// The zone is only applied to tickets in the range.
		e.ticket(ticketSpec{owner: client.ID, assignee: junior.ID})
		for _, stored := range []string{"Local", "Europe//Warsaw"} {
			t.Run(stored, func(t *testing.T) {
				if _, err := e.db.Exec(`UPDATE global_settings SET value = $1 WHERE key = $2`, stored, sla.SettingTimezone); err != nil {
					t.Fatalf("store %q: %v", stored, err)
				}
				for _, path := range []string{"/api/analytics/overview", "/api/analytics/technician/" + junior.ID.String()} {
					if code, body := e.do(http.MethodGet, path, senior, nil); code != http.StatusOK {
						t.Fatalf("GET %s = %d, want 200; body %s", path, code, body)
					}
				}
				if _, err := e.cfg.loadBusinessHours(context.Background()); err == nil || !strings.Contains(err.Error(), sla.SettingTimezone) {
					t.Fatalf("loadBusinessHours err = %v, want a %s error", err, sla.SettingTimezone)
				}
			})
		}
		// A name Go loads but Postgres does not know (written before the
		// pg_timezone_names check) also falls back for analytics. SLA
		// business time is computed in Go and keeps using the zone.
		t.Run("US/Eastern", func(t *testing.T) {
			if _, err := time.LoadLocation("US/Eastern"); err != nil {
				t.Skipf("host tzdata lacks US/Eastern: %v", err)
			}
			if _, err := e.db.Exec(`UPDATE global_settings SET value = 'US/Eastern' WHERE key = $1`, sla.SettingTimezone); err != nil {
				t.Fatalf("store: %v", err)
			}
			for _, path := range []string{"/api/analytics/overview", "/api/analytics/technician/" + junior.ID.String()} {
				if code, body := e.do(http.MethodGet, path, senior, nil); code != http.StatusOK {
					t.Fatalf("GET %s = %d, want 200; body %s", path, code, body)
				}
			}
			if _, err := e.cfg.loadBusinessHours(context.Background()); err != nil {
				t.Fatalf("loadBusinessHours err = %v, want nil (Go knows US/Eastern)", err)
			}
		})
	})

	t.Run("analytics day with a skipped midnight", func(t *testing.T) {
		// America/Havana springs forward at 00:00 on 2026-03-08, so that
		// day starts at 01:00 local (05:00 UTC). The day used to fail its
		// own round-trip check inside the trend query and answer 500.
		if _, err := time.LoadLocation("America/Havana"); err != nil {
			t.Skipf("host tzdata lacks America/Havana: %v", err)
		}
		tzBefore := *e.str(`SELECT value FROM global_settings WHERE key = $1`, sla.SettingTimezone)
		defer func() {
			_, _ = e.db.Exec(`UPDATE global_settings SET value = $1 WHERE key = $2`, tzBefore, sla.SettingTimezone)
		}()
		if code, body := e.do(http.MethodPut, "/api/settings/"+sla.SettingTimezone, senior, map[string]any{"value": "America/Havana"}); code != http.StatusOK {
			t.Fatalf("PUT business_timezone = %d; body %s", code, body)
		}
		tech := e.user("junior")
		tk := e.ticket(ticketSpec{owner: client.ID, assignee: tech.ID})
		// 01:30 local, the first half hour of the short day.
		if _, err := e.db.Exec(`UPDATE tickets SET created_at = '2026-03-08T05:30:00Z' WHERE id = $1`, tk.ID); err != nil {
			t.Fatalf("backdate: %v", err)
		}
		for _, rng := range []string{"2026-03-08", "2026-03-05:2026-03-11"} {
			code, body := e.do(http.MethodGet, "/api/analytics/technician/"+tech.ID.String()+"?range="+rng, senior, nil)
			if code != http.StatusOK {
				t.Fatalf("range %s = %d, want 200; body %s", rng, code, body)
			}
			var out struct {
				Created []TrendPoint `json:"created"`
			}
			if err := json.Unmarshal(body, &out); err != nil {
				t.Fatalf("decode: %v", err)
			}
			var total int64
			for _, p := range out.Created {
				total += p.Count
			}
			// Go buckets must match the ones Postgres returns, or the
			// ticket is dropped by fillTrend.
			if total != 1 {
				t.Fatalf("range %s created total = %d, want 1; points %+v", rng, total, out.Created)
			}
		}
	})

	t.Run("ticket list search", func(t *testing.T) {
		get := func(path string) func() (int, []byte) {
			return func() (int, []byte) { return e.do(http.MethodGet, path, senior, nil) }
		}
		runValidationCases(t, []validationCase{
			{name: "q of 200 runes is accepted", send: get("/api/tickets?q=" + polish(200)), want: http.StatusOK},
			{name: "q over 200 runes", send: get("/api/tickets?q=" + polish(201)), want: http.StatusBadRequest, wantErr: "200"},
			{name: "q with NUL", send: get("/api/tickets?q=ab%00cd"), want: http.StatusBadRequest},
			{name: "q with invalid UTF-8", send: get("/api/tickets?q=ab%FF%FEcd"), want: http.StatusBadRequest},
			{name: "trash q over 200 runes", send: get("/api/trash?q=" + polish(201)), want: http.StatusBadRequest},
		})
	})
}

func ptr(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%q", *s)
}

// TestLegacyEmailCaseDuplicatesPG: rows written before emails were stored
// lowercased may differ only by case. Every lookup is case-insensitive and
// resolves to the oldest row, whichever spelling is typed; the newer row
// cannot sign in until an admin merges or renames it.
func TestLegacyEmailCaseDuplicatesPG(t *testing.T) {
	e := newPGEnv(t)
	insert := func(email, password string, age time.Duration) uuid.UUID {
		t.Helper()
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.New()
		at := time.Now().Add(-age)
		if _, err := e.db.Exec(`INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change)
			VALUES ($1, $2, $2, $3, $4, 'client', FALSE)`, id, at, email, string(hash)); err != nil {
			t.Fatalf("insert %s: %v", email, err)
		}
		return id
	}
	const oldPass, newPass = "Old3st!pass", "Newer!pass1"
	oldest := insert("Dup.User@Example.com", oldPass, 2*time.Hour)
	insert("dup.user@example.com", newPass, time.Hour)

	got, err := e.q.GetUserByEmail(context.Background(), "DUP.USER@EXAMPLE.COM")
	if err != nil || got.ID != oldest {
		t.Fatalf("GetUserByEmail = %v (err %v), want the oldest row %v", got.ID, err, oldest)
	}

	login := func(email, password string) int {
		b, _ := json.Marshal(map[string]any{"email": email, "password": password})
		code, _ := e.raw(http.MethodPost, "/api/login", database.User{}, "application/json", b)
		return code
	}
	for _, tc := range []struct {
		email, password string
		want            int
	}{
		{"Dup.User@Example.com", oldPass, http.StatusOK},
		{"dup.user@example.com", oldPass, http.StatusOK},
		{"dup.user@example.com", newPass, http.StatusUnauthorized},
	} {
		if code := login(tc.email, tc.password); code != tc.want {
			t.Fatalf("login %q with the %s password = %d, want %d", tc.email, map[bool]string{true: "oldest row's", false: "newer row's"}[tc.password == oldPass], code, tc.want)
		}
	}
}
