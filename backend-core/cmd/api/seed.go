package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const demoEmailDomain = "ghost.local"
const demoTicketPrefix = "[demo] "

var demoRoles = []string{"admin", "senior", "mid", "junior", "client"}

type demoTicket struct {
	title       string
	description string
	status      string
	category    string
	subcategory string
	priority    string
	assignee    string
	suspended   bool
	handoverTo  string
}

func demoTickets() []demoTicket {
	return []demoTicket{
		{
			title:       demoTicketPrefix + "Printer jam",
			description: "Office printer on floor 2 keeps eating paper.",
			status:      "Open",
			category:    "Hardware",
			subcategory: "Printer",
			priority:    "Medium",
		},
		{
			title:       demoTicketPrefix + "VPN down",
			description: "Cannot reach the office network over VPN.",
			status:      "Open",
			category:    "Network",
			subcategory: "VPN",
			priority:    "High",
			assignee:    "junior",
		},
		{
			title:       demoTicketPrefix + "Monitor flicker",
			description: "External monitor flickers after docking.",
			status:      "Open",
			category:    "Hardware",
			subcategory: "Monitor",
			priority:    "Low",
			assignee:    "mid",
			suspended:   true,
		},
		{
			title:       demoTicketPrefix + "Outlook crash",
			description: "Outlook closes when opening a shared mailbox.",
			status:      "Solved",
			category:    "Software",
			subcategory: "Outlook",
			priority:    "Medium",
			assignee:    "junior",
		},
		{
			title:       demoTicketPrefix + "New laptop",
			description: "Replacement laptop imaged and ready for pickup.",
			status:      "Client Approved",
			category:    "Hardware",
			subcategory: "PC",
			priority:    "Low",
			assignee:    "senior",
		},
		{
			title:       demoTicketPrefix + "Wifi dead",
			description: "Meeting room AP has no clients connected.",
			status:      "Closed",
			category:    "Network",
			subcategory: "Wifi",
			priority:    "High",
			assignee:    "mid",
		},
		{
			title:       demoTicketPrefix + "Excel license",
			description: "Excel says the product key is invalid.",
			status:      "Open",
			category:    "Software",
			subcategory: "Excel",
			priority:    "Medium",
			assignee:    "junior",
			handoverTo:  "mid",
		},
	}
}

func seedEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func seedDemo(ctx context.Context, db *sql.DB, env string, logger *slog.Logger) error {
	if env == "production" {
		if logger != nil {
			logger.Warn("SEED_DEMO is ignored when ENV=production")
		}
		return nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin seed transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	users := make(map[string]uuid.UUID, len(demoRoles))
	createdUsers := 0
	for _, role := range demoRoles {
		email := role + "@" + demoEmailDomain
		var id uuid.UUID
		err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE email = $1`, email).Scan(&id)
		if err == nil {
			users[role] = id
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("lookup %s: %w", email, err)
		}

		hash, err := bcrypt.GenerateFromPassword([]byte(role), bcrypt.DefaultCost)
		if err != nil {
			return fmt.Errorf("hash password for %s: %w", email, err)
		}
		id = uuid.New()
		_, err = tx.ExecContext(ctx, `
			INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change)
			VALUES ($1, NOW(), NOW(), $2, $3, $4, FALSE)
		`, id, email, string(hash), role)
		if err != nil {
			return fmt.Errorf("insert %s: %w", email, err)
		}
		users[role] = id
		createdUsers++
	}

	var demoCount int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tickets WHERE title LIKE $1`, demoTicketPrefix+"%").Scan(&demoCount)
	if err != nil {
		return fmt.Errorf("count demo tickets: %w", err)
	}

	createdTickets := 0
	createdHandovers := 0
	if demoCount == 0 {
		clientID := users["client"]
		for _, ticket := range demoTickets() {
			ticketID := uuid.New()
			var assignedTo any
			var fromUser uuid.UUID
			if ticket.assignee != "" {
				id, ok := users[ticket.assignee]
				if !ok {
					return fmt.Errorf("unknown assignee role %q", ticket.assignee)
				}
				assignedTo = id
				fromUser = id
			}

			_, err = tx.ExecContext(ctx, `
				INSERT INTO tickets (
					id, created_at, updated_at, title, description, status, user_id,
					category, subcategory, priority, sla_deadline, assigned_to, is_suspended, suspended_at
				)
				VALUES (
					$1, NOW(), NOW(), $2, $3, $4, $5, $6, $7, $8, NOW() + INTERVAL '1 day', $9, $10,
					CASE WHEN $10 THEN NOW() ELSE NULL END
				)
			`, ticketID, ticket.title, ticket.description, ticket.status, clientID,
				ticket.category, ticket.subcategory, ticket.priority, assignedTo, ticket.suspended)
			if err != nil {
				return fmt.Errorf("insert ticket %q: %w", ticket.title, err)
			}
			createdTickets++

			if ticket.handoverTo == "" {
				continue
			}
			if assignedTo == nil {
				return fmt.Errorf("handover on unassigned ticket %q", ticket.title)
			}
			toUser, ok := users[ticket.handoverTo]
			if !ok {
				return fmt.Errorf("unknown handover role %q", ticket.handoverTo)
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO ticket_handovers (id, ticket_id, from_user, to_user, reason)
				VALUES ($1, $2, $3, $4, $5)
			`, uuid.New(), ticketID, fromUser, toUser, "Need someone with more Excel experience.")
			if err != nil {
				return fmt.Errorf("insert handover for %q: %w", ticket.title, err)
			}
			createdHandovers++
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit seed: %w", err)
	}

	if logger != nil {
		logger.Info("demo seed complete",
			"users_created", createdUsers,
			"tickets_created", createdTickets,
			"handovers_created", createdHandovers,
		)
	}
	return nil
}
