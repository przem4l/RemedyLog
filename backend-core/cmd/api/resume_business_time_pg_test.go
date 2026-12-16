package main

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/sla"
)

// pauseFixture is a suspension whose new deadline does not depend on the
// instant the handler resumes, so a test can assert it exactly. Business
// hours are the default 09:00-17:00 Europe/Warsaw on a single weekday D,
// three days after today, so "now" is never business time while the test
// runs. The ticket was suspended at 16:00 on the previous D, with the
// deadline at 10:00 on the next D: 2h of business time left (16:00-17:00 and
// 09:00-10:00), across six days of closed hours. On resume the 2h restart at
// the next opening, so the new deadline is 11:00 on the next D. A wall-clock
// shift would instead move the deadline by the whole four-day pause.
type pauseFixture struct {
	days        string // business_days value
	suspendedAt time.Time
	oldDeadline time.Time
	want        time.Time
}

func newPauseFixture(t *testing.T) pauseFixture {
	t.Helper()
	loc, err := time.LoadLocation(sla.DefaultTimezone)
	if err != nil {
		t.Fatalf("load %s: %v", sla.DefaultTimezone, err)
	}
	y, m, d := time.Now().In(loc).Date()
	next := time.Date(y, m, d+3, 0, 0, 0, 0, loc)
	prev := time.Date(y, m, d+3-7, 0, 0, 0, 0, loc)
	at := func(day time.Time, hour int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, loc)
	}
	n := int(next.Weekday())
	if n == 0 {
		n = 7 // 1=Mon .. 7=Sun
	}
	return pauseFixture{
		days:        strconv.Itoa(n),
		suspendedAt: at(prev, 16),
		oldDeadline: at(next, 10),
		want:        at(next, 11),
	}
}

func (f pauseFixture) settings() []database.GetBusinessHoursSettingsRow {
	return []database.GetBusinessHoursSettingsRow{
		{Key: sla.SettingStart, Value: sla.DefaultStart},
		{Key: sla.SettingEnd, Value: sla.DefaultEnd},
		{Key: sla.SettingDays, Value: f.days},
		{Key: sla.SettingTimezone, Value: sla.DefaultTimezone},
	}
}

// TestPauseExtendsDeadlineInBusinessTimePG: resume, unassign, force-assign,
// handover accept and a restore that unassigns (the assignee is no longer
// staff) of a suspended ticket store sla_deadline = resume instant + the business time
// that was left at suspension, never the old deadline shifted by the
// wall-clock pause.
func TestPauseExtendsDeadlineInBusinessTimePG(t *testing.T) {
	env := newPGEnv(t)
	f := newPauseFixture(t)
	for _, s := range f.settings() {
		if _, err := env.db.Exec(`UPDATE global_settings SET value = $2 WHERE key = $1`, s.Key, s.Value); err != nil {
			t.Fatalf("set %s: %v", s.Key, err)
		}
	}
	client, senior := env.user("client"), env.user("senior")

	ticketPath := func(tk database.Ticket, action string) string { return "/api/tickets/" + tk.ID.String() + "/" + action }
	for _, tc := range []struct {
		name    string
		trashed bool
		// run sends the request; it may prepare rows first.
		run func(tk database.Ticket, assignee database.User) (int, []byte)
	}{
		{"resume", false, func(tk database.Ticket, a database.User) (int, []byte) {
			return env.do(http.MethodPut, ticketPath(tk, "resume"), a, nil)
		}},
		{"unassign by assignee", false, func(tk database.Ticket, a database.User) (int, []byte) {
			return env.do(http.MethodPut, ticketPath(tk, "unassign"), a, nil)
		}},
		{"unassign by senior", false, func(tk database.Ticket, _ database.User) (int, []byte) {
			return env.do(http.MethodPut, ticketPath(tk, "unassign"), senior, nil)
		}},
		{"force-assign", false, func(tk database.Ticket, _ database.User) (int, []byte) {
			return env.do(http.MethodPut, ticketPath(tk, "force_assign"), senior,
				map[string]string{"assigned_to": env.user("junior").ID.String()})
		}},
		{"handover accept", false, func(tk database.Ticket, a database.User) (int, []byte) {
			to := env.user("junior")
			h := env.handover(tk.ID, a.ID, to.ID)
			return env.do(http.MethodPost, "/api/handovers/"+h.ID.String()+"/respond", to,
				map[string]string{"status": handoverStatusAccepted})
		}},
		{"restore unassigns", true, func(tk database.Ticket, a database.User) (int, []byte) {
			env.setRole(a.ID, "client")
			return env.do(http.MethodPut, ticketPath(tk, "restore"), client, nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			junior := env.user("junior")
			tk := env.ticket(ticketSpec{owner: client.ID, assignee: junior.ID, suspended: true,
				suspendedAt: f.suspendedAt, deadline: f.oldDeadline, trashed: tc.trashed})
			before := time.Now()
			code, body := tc.run(tk, junior)
			after := time.Now()
			if code != http.StatusOK {
				t.Fatalf("status = %d, want 200; %s", code, body)
			}
			// Oracle check of the fixture: the production calculation gives
			// the same instant at both ends of the request.
			bh, err := env.cfg.loadBusinessHours(context.Background())
			if err != nil {
				t.Fatalf("business hours: %v", err)
			}
			for _, at := range []time.Time{before, after} {
				if got := sla.ExtendDeadlineAfterPause(f.oldDeadline, f.suspendedAt, at, bh); !got.Equal(f.want) {
					t.Fatalf("fixture: ExtendDeadlineAfterPause at %v = %v, want %v", at, got, f.want)
				}
			}
			stored := env.load(tk.ID)
			if tc.trashed && (stored.DeletedAt.Valid || stored.AssignedTo.Valid) {
				t.Errorf("restore: deleted_at=%v assigned_to=%v, want restored and unassigned", stored.DeletedAt, stored.AssignedTo)
			}
			if stored.IsSuspended || stored.SuspendedAt.Valid {
				t.Errorf("suspension not cleared: is_suspended=%v suspended_at=%v", stored.IsSuspended, stored.SuspendedAt)
			}
			if !stored.SlaDeadline.Valid || !stored.SlaDeadline.Time.Equal(f.want) {
				t.Fatalf("sla_deadline = %v, want %v (old %v, wall-clock shift would give %v)",
					stored.SlaDeadline.Time.In(f.want.Location()), f.want, f.oldDeadline,
					f.oldDeadline.Add(before.Sub(f.suspendedAt)))
			}
		})
	}
}
