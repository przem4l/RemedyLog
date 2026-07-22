package main

import (
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

type User struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
}

func databaseUserToUser(dbUser database.User) User {
	return User{
		ID:        dbUser.ID,
		CreatedAt: dbUser.CreatedAt,
		UpdatedAt: dbUser.UpdatedAt,
		Email:     dbUser.Email,
		Role:      dbUser.Role,
	}
}

type Ticket struct {
	ID          uuid.UUID  `json:"id"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	UserID      uuid.UUID  `json:"user_id"`
	Category    string     `json:"category"`
	Subcategory *string    `json:"subcategory"`
	Priority    string     `json:"priority"`
	SlaDeadline *time.Time `json:"sla_deadline,omitempty"`
	AssignedTo  *uuid.UUID `json:"assigned_to,omitempty"`
	IsSuspended bool       `json:"is_suspended"`
}

func databaseTicketToTicket(dbTicket database.Ticket) Ticket {
	var subcategory *string
	if dbTicket.Subcategory.Valid {
		subcategory = &dbTicket.Subcategory.String
	}

	var sla *time.Time
	if dbTicket.SlaDeadline.Valid {
		sla = &dbTicket.SlaDeadline.Time
	}

	var assignedTo *uuid.UUID
	if dbTicket.AssignedTo.Valid {
		assignedTo = &dbTicket.AssignedTo.UUID
	}

	return Ticket{
		ID:          dbTicket.ID,
		CreatedAt:   dbTicket.CreatedAt,
		UpdatedAt:   dbTicket.UpdatedAt,
		Title:       dbTicket.Title,
		Description: dbTicket.Description,
		Status:      dbTicket.Status,
		UserID:      dbTicket.UserID,
		Category:    dbTicket.Category,
		Subcategory: subcategory,
		Priority:    dbTicket.Priority,
		SlaDeadline: sla,
		AssignedTo:  assignedTo,
		IsSuspended: dbTicket.IsSuspended,
	}
}

func databaseTicketsToTickets(dbTickets []database.Ticket) []Ticket {
	tickets := make([]Ticket, 0, len(dbTickets))
	for _, dbTicket := range dbTickets {
		tickets = append(tickets, databaseTicketToTicket(dbTicket))
	}
	return tickets
}
