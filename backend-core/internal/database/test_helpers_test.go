package database

import (
	"context"
	"fmt"
	"math/rand"
	"testing"

	"github.com/google/uuid"
)

func RandomString(n int) string {
	var letters = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")
	s := make([]rune, n)
	for i := range s {
		s[i] = letters[rand.Intn(len(letters))]
	}
	return string(s)
}

func CreateRandomUser(t *testing.T, queries *Queries) User {
	t.Helper()
	user, err := queries.CreateUser(context.Background(), CreateUserParams{
		Email:          fmt.Sprintf("%s@test.com", RandomString(6)),
		HashedPassword: "hashed_password",
	})
	if err != nil {
		t.Fatalf("Failed to create random user: %v", err)
	}
	return user
}

func CreateRandomTicket(t *testing.T, queries *Queries, userID uuid.UUID) Ticket {
	t.Helper()
	ticket, err := queries.CreateTicket(context.Background(), CreateTicketParams{
		Title:       fmt.Sprintf("Random Ticket %s", RandomString(6)),
		Description: "This is a random ticket description.",
		UserID:      userID,
		Category:    "Hardware",
	})
	if err != nil {
		t.Fatalf("Failed to create random ticket: %v", err)
	}
	return ticket
}
