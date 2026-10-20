package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const demoEmailDomain = "ghost.local"
const demoTicketPrefix = "[demo] "

var demoRoles = []string{"admin", "senior", "mid", "junior", "client"}
var extraDemoClients = []string{"client2", "client3"}

type demoTicket struct {
	title       string
	description string
	status      string
	category    string
	subcategory string
	priority    string
	assignee    string
	owner       string
	suspended   bool
	handoverTo  string
	createdDays int
	updatedDays int
}

type demoRouting struct {
	category    string
	subcategory string
	assignee    string
}

type demoVIP struct {
	client     string
	technician string
}

func demoTickets() []demoTicket {
	return []demoTicket{
		{title: demoTicketPrefix + "Printer jam", description: "Office printer on floor 2 keeps eating paper.", status: "Open", category: "Hardware", subcategory: "Printer", priority: "Medium"},
		{title: demoTicketPrefix + "VPN down", description: "Cannot reach the office network over VPN.", status: "Open", category: "Network", subcategory: "VPN", priority: "High", assignee: "junior", createdDays: 1},
		{title: demoTicketPrefix + "Monitor flicker", description: "External monitor flickers after docking.", status: "Open", category: "Hardware", subcategory: "Monitor", priority: "Low", assignee: "mid", suspended: true, createdDays: 3},
		{title: demoTicketPrefix + "Outlook crash", description: "Outlook closes when opening a shared mailbox.", status: "Solved", category: "Software", subcategory: "Outlook", priority: "Medium", assignee: "junior", createdDays: 6, updatedDays: 5},
		{title: demoTicketPrefix + "New laptop", description: "Replacement laptop imaged and ready for pickup.", status: "Client Approved", category: "Hardware", subcategory: "PC", priority: "Low", assignee: "senior", createdDays: 8, updatedDays: 7},
		{title: demoTicketPrefix + "Wifi dead", description: "Meeting room AP has no clients connected.", status: "Closed", category: "Network", subcategory: "Wifi", priority: "High", assignee: "mid", createdDays: 11, updatedDays: 9},
		{title: demoTicketPrefix + "Excel license", description: "Excel says the product key is invalid.", status: "Open", category: "Software", subcategory: "Excel", priority: "Medium", assignee: "junior", handoverTo: "mid", createdDays: 2},
		{title: demoTicketPrefix + "Keyboard missing", description: "Hot desk has no keyboard.", status: "Open", category: "Hardware", subcategory: "Peripheral", priority: "Low"},
		{title: demoTicketPrefix + "Docking station", description: "USB-C dock does not charge the laptop.", status: "Open", category: "Hardware", subcategory: "PC", priority: "Medium", createdDays: 2, owner: "client2"},
		{title: demoTicketPrefix + "Guest wifi portal", description: "Captive portal never loads on phones.", status: "Open", category: "Network", subcategory: "Wifi", priority: "High", createdDays: 4},
		{title: demoTicketPrefix + "Teams login loop", description: "Teams keeps asking for the password.", status: "Open", category: "Software", subcategory: "Teams", priority: "Medium", createdDays: 6, owner: "client3"},
		{title: demoTicketPrefix + "Phone not ringing", description: "Desk phone stays silent on inbound calls.", status: "Open", category: "Other", subcategory: "", priority: "Low", createdDays: 9},
		{title: demoTicketPrefix + "HDMI dongle", description: "Meeting room dongle is missing.", status: "Open", category: "Hardware", subcategory: "Peripheral", priority: "Low", createdDays: 12},
		{title: demoTicketPrefix + "Word templates", description: "Letterhead templates vanished from Word.", status: "Open", category: "Software", subcategory: "Word", priority: "Medium", assignee: "junior", createdDays: 1},
		{title: demoTicketPrefix + "Router reboot loop", description: "Floor 3 router reboots every hour.", status: "Open", category: "Network", subcategory: "Router", priority: "High", assignee: "mid", createdDays: 2},
		{title: demoTicketPrefix + "AD password expiry", description: "Account expires tonight and the reset page fails.", status: "Open", category: "Software", subcategory: "Active Directory", priority: "Medium", assignee: "mid", handoverTo: "senior", createdDays: 5, owner: "client2"},
		{title: demoTicketPrefix + "Shared drive mapping", description: "H: drive is missing after the domain join.", status: "Open", category: "Software", subcategory: "Active Directory", priority: "Low", assignee: "mid", suspended: true, createdDays: 7},
		{title: demoTicketPrefix + "Server disk full", description: "File server C: is at 99%.", status: "Open", category: "Network", subcategory: "Server", priority: "Critical", assignee: "senior", handoverTo: "admin", createdDays: 1},
		{title: demoTicketPrefix + "Firewall change", description: "Need a temporary rule for the vendor VPN.", status: "Open", category: "Network", subcategory: "Router", priority: "High", assignee: "senior", createdDays: 4},
		{title: demoTicketPrefix + "New starter laptop", description: "Laptop for Monday starter still not imaged.", status: "Open", category: "Hardware", subcategory: "PC", priority: "Medium", assignee: "senior", createdDays: 8, owner: "client3"},
		{title: demoTicketPrefix + "Mailbox quota", description: "Mailbox is full and cannot send.", status: "Open", category: "Software", subcategory: "Outlook", priority: "Low", assignee: "senior", createdDays: 10},
		{title: demoTicketPrefix + "Root CA renewal", description: "Internal CA expires next week.", status: "Open", category: "Other", subcategory: "", priority: "High", assignee: "admin", createdDays: 3},
		{title: demoTicketPrefix + "Backup job failed", description: "Nightly backup exited with code 1.", status: "Open", category: "Network", subcategory: "Server", priority: "Critical", assignee: "admin", createdDays: 6},
		{title: demoTicketPrefix + "Printer firmware", description: "Printer asked for a firmware update then jammed.", status: "Closed", category: "Hardware", subcategory: "Printer", priority: "Medium", assignee: "junior", createdDays: 13, updatedDays: 12},
		{title: demoTicketPrefix + "Monitor stand", description: "Broken stand replaced.", status: "Solved", category: "Hardware", subcategory: "Monitor", priority: "Low", assignee: "mid", createdDays: 12, updatedDays: 11},
		{title: demoTicketPrefix + "VPN split tunnel", description: "Split tunnel profile pushed.", status: "Closed", category: "Network", subcategory: "VPN", priority: "High", assignee: "senior", createdDays: 12, updatedDays: 10},
		{title: demoTicketPrefix + "Outlook signature", description: "Company signature restored.", status: "Client Approved", category: "Software", subcategory: "Outlook", priority: "Low", assignee: "junior", createdDays: 11, updatedDays: 10, owner: "client2"},
		{title: demoTicketPrefix + "Excel pivot", description: "Pivot cache rebuilt.", status: "Solved", category: "Software", subcategory: "Excel", priority: "Medium", assignee: "mid", createdDays: 11, updatedDays: 9},
		{title: demoTicketPrefix + "Wifi survey", description: "Dead spots mapped and AP moved.", status: "Closed", category: "Network", subcategory: "Wifi", priority: "Medium", assignee: "senior", createdDays: 10, updatedDays: 8},
		{title: demoTicketPrefix + "PC imaging", description: "Laptop reimaged and handed over.", status: "Client Approved", category: "Hardware", subcategory: "PC", priority: "Low", assignee: "junior", createdDays: 9, updatedDays: 8},
		{title: demoTicketPrefix + "Teams noise", description: "Noise suppression turned on.", status: "Solved", category: "Software", subcategory: "Teams", priority: "Low", assignee: "mid", createdDays: 9, updatedDays: 7, owner: "client3"},
		{title: demoTicketPrefix + "Router config", description: "QoS policy applied.", status: "Closed", category: "Network", subcategory: "Router", priority: "High", assignee: "senior", createdDays: 8, updatedDays: 6},
		{title: demoTicketPrefix + "Word crash", description: "Autosave recovered the file.", status: "Solved", category: "Software", subcategory: "Word", priority: "Medium", assignee: "junior", createdDays: 7, updatedDays: 6},
		{title: demoTicketPrefix + "Server patch", description: "Patch Tuesday applied.", status: "Closed", category: "Network", subcategory: "Server", priority: "High", assignee: "admin", createdDays: 7, updatedDays: 5},
		{title: demoTicketPrefix + "Printer toner", description: "Toner replaced on floor 4.", status: "Client Approved", category: "Hardware", subcategory: "Printer", priority: "Low", assignee: "mid", createdDays: 6, updatedDays: 5},
		{title: demoTicketPrefix + "AD unlock", description: "Account unlocked after lockout.", status: "Solved", category: "Software", subcategory: "Active Directory", priority: "Medium", assignee: "junior", createdDays: 5, updatedDays: 4},
		{title: demoTicketPrefix + "Peripheral mouse", description: "Replacement mouse issued.", status: "Closed", category: "Hardware", subcategory: "Peripheral", priority: "Low", assignee: "mid", createdDays: 4, updatedDays: 3},
		{title: demoTicketPrefix + "PowerPoint fonts", description: "Missing fonts installed.", status: "Solved", category: "Software", subcategory: "PowerPoint", priority: "Low", assignee: "senior", createdDays: 4, updatedDays: 2},
		{title: demoTicketPrefix + "VPN MFA", description: "MFA prompt fixed for the laptop.", status: "Client Approved", category: "Network", subcategory: "VPN", priority: "High", assignee: "junior", createdDays: 3, updatedDays: 2, owner: "client2"},
		{title: demoTicketPrefix + "Other badge", description: "Access badge recoded.", status: "Closed", category: "Other", subcategory: "", priority: "Medium", assignee: "admin", createdDays: 3, updatedDays: 1},
		{title: demoTicketPrefix + "Monitor color", description: "Color profile reset.", status: "Solved", category: "Hardware", subcategory: "Monitor", priority: "Low", assignee: "mid", createdDays: 2, updatedDays: 1},
		{title: demoTicketPrefix + "Teams outage", description: "Client cache cleared after the outage.", status: "Closed", category: "Software", subcategory: "Teams", priority: "High", assignee: "senior", createdDays: 1, updatedDays: 0},
		{title: demoTicketPrefix + "Excel addin", description: "Broken add-in removed.", status: "Solved", category: "Software", subcategory: "Excel", priority: "Medium", assignee: "junior", createdDays: 1, updatedDays: 0},
		{title: demoTicketPrefix + "Wifi guest", description: "Guest SSID restored.", status: "Client Approved", category: "Network", subcategory: "Wifi", priority: "Medium", assignee: "mid", createdDays: 0, updatedDays: 0, owner: "client3"},
	}
}

func demoRoutingRules() []demoRouting {
	return []demoRouting{
		{category: "Hardware", subcategory: "Printer", assignee: "junior"},
		{category: "Software", assignee: "mid"},
		{category: "Network", subcategory: "VPN", assignee: "senior"},
		{category: "Other", assignee: "admin"},
	}
}

func demoVIPRoutes() []demoVIP {
	return []demoVIP{
		{client: "client", technician: "senior"},
		{client: "client2", technician: "mid"},
	}
}

func demoTicketStamp(ticket demoTicket, now time.Time) (createdAt, updatedAt, deadline time.Time) {
	createdAt = now.Add(-time.Duration(ticket.createdDays) * 24 * time.Hour)
	updatedAt = createdAt
	if ticket.status != "Open" {
		updatedAt = now.Add(-time.Duration(ticket.updatedDays) * 24 * time.Hour)
	}
	deadline = createdAt.Add(24 * time.Hour)
	return createdAt, updatedAt, deadline
}

func demoGhostEmails() int {
	return len(demoRoles) + len(extraDemoClients)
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

	users := make(map[string]uuid.UUID, demoGhostEmails())
	createdUsers := 0
	for _, role := range append(append([]string{}, demoRoles...), extraDemoClients...) {
		email := role + "@" + demoEmailDomain
		accountRole := role
		if strings.HasPrefix(role, "client") {
			accountRole = "client"
		}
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
		`, id, email, string(hash), accountRole)
		if err != nil {
			return fmt.Errorf("insert %s: %w", email, err)
		}
		users[role] = id
		createdUsers++
	}

	now := time.Now()
	createdTickets := 0
	createdHandovers := 0
	for _, ticket := range demoTickets() {
		createdAt, updatedAt, deadline := demoTicketStamp(ticket, now)
		var exists bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tickets WHERE title = $1)`, ticket.title).Scan(&exists)
		if err != nil {
			return fmt.Errorf("lookup ticket %q: %w", ticket.title, err)
		}
		if exists {
			_, err = tx.ExecContext(ctx, `
				UPDATE tickets SET created_at = $2, updated_at = $3, sla_deadline = $4
				WHERE title = $1
			`, ticket.title, createdAt, updatedAt, deadline)
			if err != nil {
				return fmt.Errorf("stamp ticket %q: %w", ticket.title, err)
			}
			continue
		}

		ownerKey := ticket.owner
		if ownerKey == "" {
			ownerKey = "client"
		}
		ownerID, ok := users[ownerKey]
		if !ok {
			return fmt.Errorf("unknown owner %q", ownerKey)
		}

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
		var suspendedAt any
		if ticket.suspended {
			suspendedAt = createdAt
		}

		_, err = tx.ExecContext(ctx, `
			INSERT INTO tickets (
				id, created_at, updated_at, title, description, status, user_id,
				category, subcategory, priority, sla_deadline, assigned_to, is_suspended, suspended_at
			)
			VALUES (
				$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14
			)
		`, ticketID, createdAt, updatedAt, ticket.title, ticket.description, ticket.status, ownerID,
			ticket.category, nullIfEmpty(ticket.subcategory), ticket.priority, deadline, assignedTo, ticket.suspended, suspendedAt)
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
		`, uuid.New(), ticketID, fromUser, toUser, "Need another pair of hands on this one.")
		if err != nil {
			return fmt.Errorf("insert handover for %q: %w", ticket.title, err)
		}
		createdHandovers++
	}

	createdRoutes := 0
	for _, rule := range demoRoutingRules() {
		assigneeID, ok := users[rule.assignee]
		if !ok {
			return fmt.Errorf("unknown routing assignee %q", rule.assignee)
		}
		var exists bool
		err = tx.QueryRowContext(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM routing_rules
				WHERE category = $1 AND subcategory IS NOT DISTINCT FROM $2
			)
		`, rule.category, nullIfEmpty(rule.subcategory)).Scan(&exists)
		if err != nil {
			return fmt.Errorf("lookup routing %s/%s: %w", rule.category, rule.subcategory, err)
		}
		if exists {
			continue
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO routing_rules (id, assigned_to, created_at, category, subcategory)
			VALUES ($1, $2, NOW(), $3, $4)
		`, uuid.New(), assigneeID, rule.category, nullIfEmpty(rule.subcategory))
		if err != nil {
			return fmt.Errorf("insert routing %s/%s: %w", rule.category, rule.subcategory, err)
		}
		createdRoutes++
	}

	createdVIP := 0
	for _, route := range demoVIPRoutes() {
		clientID, ok := users[route.client]
		if !ok {
			return fmt.Errorf("unknown VIP client %q", route.client)
		}
		techID, ok := users[route.technician]
		if !ok {
			return fmt.Errorf("unknown VIP technician %q", route.technician)
		}
		var exists bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM vip_routings WHERE client_id = $1)`, clientID).Scan(&exists)
		if err != nil {
			return fmt.Errorf("lookup VIP %s: %w", route.client, err)
		}
		if exists {
			continue
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO vip_routings (id, client_id, technician_id, created_at)
			VALUES ($1, $2, $3, NOW())
		`, uuid.New(), clientID, techID)
		if err != nil {
			return fmt.Errorf("insert VIP %s: %w", route.client, err)
		}
		createdVIP++
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit seed: %w", err)
	}

	if logger != nil {
		logger.Info("demo seed complete",
			"users_created", createdUsers,
			"tickets_created", createdTickets,
			"handovers_created", createdHandovers,
			"routing_created", createdRoutes,
			"vip_created", createdVIP,
		)
	}
	return nil
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}
