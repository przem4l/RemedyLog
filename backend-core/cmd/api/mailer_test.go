package main

import (
	"strings"
	"testing"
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
