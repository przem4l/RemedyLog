package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestAppOrigin(t *testing.T) {
	cases := []struct {
		cors, public, want string
	}{
		{"https://remedylog.example.com", "", "https://remedylog.example.com"},
		{"*", "http://localhost:8081", "http://localhost:8081"},
		{"*", "", "http://localhost:8081"},
		{"", "http://localhost:8081/", "http://localhost:8081"},
	}
	for _, tc := range cases {
		got := appOrigin(tc.cors, tc.public)
		if got != tc.want {
			t.Errorf("appOrigin(%q, %q) = %q, want %q", tc.cors, tc.public, got, tc.want)
		}
	}
}

func TestResetPasswordURL(t *testing.T) {
	got := resetPasswordURL("http://localhost:8081", "a b")
	want := "http://localhost:8081/reset-password?token=a+b"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestPasswordResetMessage(t *testing.T) {
	msg := string(passwordResetMessage("noreply@remedylog.local", "user@example.com", "http://localhost:8081/reset-password?token=abc"))
	if !strings.Contains(msg, "http://localhost:8081/reset-password?token=abc") {
		t.Fatalf("missing reset link: %s", msg)
	}
	if !strings.Contains(msg, "Subject: Reset your RemedyLog password") {
		t.Fatalf("missing subject: %s", msg)
	}
}

func TestTicketNoticeMessage(t *testing.T) {
	msg := string(ticketNoticeMessage("noreply@remedylog.local", "tech@example.com", "Ticket assigned to you", "A ticket was assigned to you.\nhttp://localhost:8081/tickets/abc"))
	if !strings.Contains(msg, "Subject: Ticket assigned to you") {
		t.Fatalf("missing subject: %s", msg)
	}
	if !strings.Contains(msg, "/tickets/abc") {
		t.Fatalf("missing ticket link: %s", msg)
	}
}

func TestNewSMTPMailer(t *testing.T) {
	mailer, err := newSMTPMailer("mailpit", "1025", "noreply@remedylog.local")
	if err != nil {
		t.Fatal(err)
	}
	if mailer.addr != "mailpit:1025" {
		t.Errorf("addr = %q", mailer.addr)
	}
	if _, err := newSMTPMailer("mailpit", "1025", ""); err == nil {
		t.Fatal("expected error for empty from")
	}
}

func testAPILogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestNotifyUserTicket(t *testing.T) {
	actorID := uuid.New()
	recipientID := uuid.New()
	recipient := database.User{ID: recipientID, Email: "tech@ghost.local"}

	t.Run("skips self", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer, Logger: testAPILogger()}

		cfg.notifyUserTicket(context.Background(), actorID, actorID, "Ticket assigned to you", "body")

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})

	t.Run("nil mailer does not crash", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		cfg := &apiConfig{DB: db, Logger: testAPILogger()}

		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		cfg.notifyUserTicket(context.Background(), recipientID, actorID, "Ticket assigned to you", "body")
	})

	t.Run("smtp error is best effort", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		db.EXPECT().GetUserById(gomock.Any(), recipientID).Return(recipient, nil).Times(1)
		mailer := &stubMailer{err: errors.New("smtp down")}
		cfg := &apiConfig{DB: db, Mailer: mailer, Logger: testAPILogger()}

		cfg.notifyUserTicket(context.Background(), recipientID, actorID, "Ticket assigned to you", "body")

		if mailer.calls != 1 {
			t.Errorf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != recipient.Email {
			t.Errorf("mail to = %q", mailer.to)
		}
	})

	t.Run("sends to recipient", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		db.EXPECT().GetUserById(gomock.Any(), recipientID).Return(recipient, nil).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer, CorsOrigin: "http://localhost:8081"}

		cfg.notifyUserTicket(context.Background(), recipientID, actorID, "Ticket assigned to you", "body")

		if mailer.calls != 1 {
			t.Fatalf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != recipient.Email {
			t.Errorf("mail to = %q", mailer.to)
		}
		if !strings.Contains(mailer.url, "Ticket assigned to you") {
			t.Errorf("notice = %q", mailer.url)
		}
	})
}

func TestNotifyAssignedSkipsUnassignedAndSelf(t *testing.T) {
	actorID := uuid.New()
	assigneeID := uuid.New()
	ticket := database.Ticket{
		ID:         uuid.New(),
		Title:      "VPN is down",
		AssignedTo: uuid.NullUUID{UUID: assigneeID, Valid: true},
	}

	t.Run("unassigned is no-op", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}

		cfg.notifyAssigned(context.Background(), database.Ticket{ID: ticket.ID, Title: ticket.Title}, actorID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})

	t.Run("skips when actor is assignee", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}

		cfg.notifyAssigned(context.Background(), ticket, assigneeID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})
}

func TestNotifyCommentSkipsSelf(t *testing.T) {
	ownerID := uuid.New()
	techID := uuid.New()
	ticketID := uuid.New()
	ticket := database.Ticket{
		ID:         ticketID,
		UserID:     ownerID,
		Title:      "Printer jam",
		AssignedTo: uuid.NullUUID{UUID: techID, Valid: true},
	}
	owner := database.User{ID: ownerID, Email: "client@ghost.local"}
	tech := database.User{ID: techID, Email: "junior@ghost.local"}

	t.Run("owner comments notifies assignee", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		db.EXPECT().GetUserById(gomock.Any(), techID).Return(tech, nil).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer, CorsOrigin: "http://localhost:8081"}

		cfg.notifyComment(context.Background(), ticket, ownerID)

		if mailer.calls != 1 {
			t.Fatalf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != tech.Email {
			t.Errorf("mail to = %q, want assignee", mailer.to)
		}
	})

	t.Run("assignee comments notifies owner", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		db.EXPECT().GetUserById(gomock.Any(), ownerID).Return(owner, nil).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer, CorsOrigin: "http://localhost:8081"}

		cfg.notifyComment(context.Background(), ticket, techID)

		if mailer.calls != 1 {
			t.Fatalf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != owner.Email {
			t.Errorf("mail to = %q, want owner", mailer.to)
		}
	})

	t.Run("owner comments on unassigned ticket is no-op", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}
		unassigned := ticket
		unassigned.AssignedTo = uuid.NullUUID{}

		cfg.notifyComment(context.Background(), unassigned, ownerID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})

	t.Run("owner who is also assignee skips self", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}
		selfAssigned := ticket
		selfAssigned.AssignedTo = uuid.NullUUID{UUID: ownerID, Valid: true}

		cfg.notifyComment(context.Background(), selfAssigned, ownerID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})
}

func TestNotifyAssignedIDSkipsSelfAndNilMailer(t *testing.T) {
	actorID := uuid.New()
	assigneeID := uuid.New()
	ticketID := uuid.New()

	t.Run("skips when actor is assignee", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}

		cfg.notifyAssignedID(context.Background(), ticketID, actorID, actorID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})

	t.Run("nil mailer does not crash", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		cfg := &apiConfig{DB: db}

		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		cfg.notifyAssignedID(context.Background(), ticketID, assigneeID, actorID)
	})
}
