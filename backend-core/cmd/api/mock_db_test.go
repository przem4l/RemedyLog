package main

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

type mockDB struct {
	database.Querier
}

func (m *mockDB) CreateUser(ctx context.Context, arg database.CreateUserParams) (database.User, error) {
	return database.User{
		ID:             uuid.New(),
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
		Email:          arg.Email,
		HashedPassword: arg.HashedPassword,
		ApiKey:         "test-api-key",
		Role:           "client",
	}, nil
}

func (m *mockDB) CreateTicket(ctx context.Context, arg database.CreateTicketParams) (database.Ticket, error) {
	return database.Ticket{
		ID:          uuid.New(),
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
		Title:       arg.Title,
		Description: arg.Description,
		Status:      "Open",
		UserID:      arg.UserID,
		Category:    arg.Category,
		Subcategory: arg.Subcategory,
		Priority:    arg.Priority,
		SlaDeadline: arg.SlaDeadline,
		AssignedTo:  arg.AssignedTo,
	}, nil
}

func (m *mockDB) GetRoleLimit(ctx context.Context, roleName string) (int32, error) {
	if roleName == "junior" {
		return 3, nil
	}
	return 10, nil
}

func (m *mockDB) GetSLAHours(ctx context.Context, priorityLevel string) (int32, error) {
	return 24, nil
}

func (m *mockDB) GetActiveTicketCount(ctx context.Context, assignedTo uuid.NullUUID) (int64, error) {
	return 1, nil
}

func (m *mockDB) AssignTicket(ctx context.Context, arg database.AssignTicketParams) (database.Ticket, error) {
	return database.Ticket{
		ID:         arg.ID,
		AssignedTo: arg.AssignedTo,
		Status:     "Open",
	}, nil
}

func (m *mockDB) GetTicketsForUser(ctx context.Context, userID uuid.UUID) ([]database.Ticket, error) {
	return []database.Ticket{
		{
			ID:          uuid.New(),
			Title:       "Mocked Ticket",
			Description: "Mocked Description",
			UserID:      userID,
		},
	}, nil
}

func (m *mockDB) SuspendTicket(ctx context.Context, arg database.SuspendTicketParams) (database.Ticket, error) {
	return database.Ticket{
		ID:          arg.ID,
		AssignedTo:  arg.AssignedTo,
		IsSuspended: true,
		Status:      "Open",
	}, nil
}

func (m *mockDB) UpdateSLAHours(ctx context.Context, arg database.UpdateSLAHoursParams) (database.SlaSetting, error) {
	return database.SlaSetting{
		PriorityLevel: arg.PriorityLevel,
		DeadlineHours: arg.DeadlineHours,
	}, nil
}

func (m *mockDB) UnassignTicketAdmin(ctx context.Context, id uuid.UUID) (database.Ticket, error) {
	return database.Ticket{ID: id, IsSuspended: false, Status: "Open"}, nil
}

func (m *mockDB) UnassignTicketOwner(ctx context.Context, arg database.UnassignTicketOwnerParams) (database.Ticket, error) {
	return database.Ticket{ID: arg.ID, IsSuspended: false, Status: "Open"}, nil
}

func (m *mockDB) ForceAssignTicket(ctx context.Context, arg database.ForceAssignTicketParams) (database.Ticket, error) {
	return database.Ticket{ID: arg.ID, AssignedTo: arg.AssignedTo, IsSuspended: false, Status: "Open"}, nil
}

func (m *mockDB) GetUserById(ctx context.Context, id uuid.UUID) (database.User, error) {
	return database.User{ID: id, Role: "junior"}, nil
}

func (m *mockDB) CreateAuditLog(ctx context.Context, arg database.CreateAuditLogParams) (database.AuditLog, error) {
	return database.AuditLog{
		ID:        uuid.New(),
		TicketID:  arg.TicketID,
		UserID:    arg.UserID,
		Action:    arg.Action,
		CreatedAt: time.Now(),
	}, nil
}

func (m *mockDB) GetAuditLogsForTicket(ctx context.Context, ticketID uuid.UUID) ([]database.AuditLog, error) {
	return []database.AuditLog{
		{
			ID:        uuid.New(),
			TicketID:  ticketID,
			UserID:    uuid.New(),
			Action:    "TICKET_CREATED",
			CreatedAt: time.Now(),
		},
	}, nil
}

func (m *mockDB) GetGlobalSetting(ctx context.Context, key string) (string, error) {
	if key == "MAX_UPLOAD_SIZE_BYTES" {
		return "5242880", nil
	}
	return "", errors.New("setting not found")
}

func (m *mockDB) UpdateGlobalSetting(ctx context.Context, arg database.UpdateGlobalSettingParams) (database.GlobalSetting, error) {
	return database.GlobalSetting{Key: arg.Key, Value: arg.Value, UpdatedAt: time.Now()}, nil
}

func (m *mockDB) CreateComment(ctx context.Context, arg database.CreateCommentParams) (database.TicketComment, error) {
	return database.TicketComment{
		ID:        uuid.New(),
		TicketID:  arg.TicketID,
		UserID:    arg.UserID,
		Content:   arg.Content,
		CreatedAt: time.Now(),
	}, nil
}

func (m *mockDB) GetCommentsForTicket(ctx context.Context, ticketID uuid.UUID) ([]database.TicketComment, error) {
	return []database.TicketComment{}, nil
}

func (m *mockDB) CreateAttachment(ctx context.Context, arg database.CreateAttachmentParams) (database.TicketAttachment, error) {
	return database.TicketAttachment{
		ID:        uuid.New(),
		TicketID:  arg.TicketID,
		UserID:    arg.UserID,
		FileName:  arg.FileName,
		FileUrl:   arg.FileUrl,
		MimeType:  arg.MimeType,
		SizeBytes: arg.SizeBytes,
		CreatedAt: time.Now(),
	}, nil
}

func (m *mockDB) GetAttachmentsForTicket(ctx context.Context, ticketID uuid.UUID) ([]database.TicketAttachment, error) {
	return []database.TicketAttachment{}, nil
}

func (m *mockDB) GetTeamStats(ctx context.Context) (database.GetTeamStatsRow, error) {
	return database.GetTeamStatsRow{
		TotalTickets:      100,
		OpenTickets:       20,
		ResolvedTickets:   70,
		InProgressTickets: 10,
	}, nil
}

func (m *mockDB) GetTechnicianPerformance(ctx context.Context, assignedTo uuid.NullUUID) (database.GetTechnicianPerformanceRow, error) {
	return database.GetTechnicianPerformanceRow{
		ResolvedTickets: 45,
		ActiveTickets:   3,
	}, nil
}

func (m *mockDB) CreateRoutingRule(ctx context.Context, arg database.CreateRoutingRuleParams) (database.RoutingRule, error) {
	return database.RoutingRule{
		ID:         arg.ID,
		Keyword:    arg.Keyword,
		AssignedTo: arg.AssignedTo,
		CreatedAt:  time.Now(),
	}, nil
}

func (m *mockDB) GetAllRoutingRules(ctx context.Context) ([]database.RoutingRule, error) {
	return []database.RoutingRule{}, nil
}
