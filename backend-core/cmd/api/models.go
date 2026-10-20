package main

import (
	"database/sql"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
)

func nullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	return &ns.String
}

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

func databaseUsersToUsers(dbUsers []database.User) []User {
	users := make([]User, 0, len(dbUsers))
	for _, dbUser := range dbUsers {
		users = append(users, databaseUserToUser(dbUser))
	}
	return users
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
	DeletedAt   *time.Time `json:"deleted_at,omitempty"`
	PurgeAt     *time.Time `json:"purge_at,omitempty"`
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

	var deletedAt *time.Time
	var purgeAt *time.Time
	if dbTicket.DeletedAt.Valid {
		t := dbTicket.DeletedAt.Time
		deletedAt = &t
		p := t.Add(trashRetention)
		purgeAt = &p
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
		DeletedAt:   deletedAt,
		PurgeAt:     purgeAt,
	}
}

func databaseTicketsToTickets(dbTickets []database.Ticket) []Ticket {
	tickets := make([]Ticket, 0, len(dbTickets))
	for _, dbTicket := range dbTickets {
		tickets = append(tickets, databaseTicketToTicket(dbTicket))
	}
	return tickets
}

type Comment struct {
	ID        uuid.UUID `json:"id"`
	TicketID  uuid.UUID `json:"ticket_id"`
	UserID    uuid.UUID `json:"user_id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

func databaseCommentToComment(dbComment database.TicketComment) Comment {
	return Comment{
		ID:        dbComment.ID,
		TicketID:  dbComment.TicketID,
		UserID:    dbComment.UserID,
		Content:   dbComment.Content,
		CreatedAt: dbComment.CreatedAt,
	}
}

func databaseCommentsToComments(dbComments []database.TicketComment) []Comment {
	comments := make([]Comment, 0, len(dbComments))
	for _, dbComment := range dbComments {
		comments = append(comments, databaseCommentToComment(dbComment))
	}
	return comments
}

type Attachment struct {
	ID        uuid.UUID `json:"id"`
	TicketID  uuid.UUID `json:"ticket_id"`
	UserID    uuid.UUID `json:"user_id"`
	FileName  string    `json:"file_name"`
	FileURL   string    `json:"file_url"`
	MimeType  string    `json:"mime_type"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

func attachmentDownloadURL(id uuid.UUID) string {
	return "/api/attachments/" + id.String() + "/file"
}

func databaseAttachmentToAttachment(dbAttachment database.TicketAttachment) Attachment {
	return Attachment{
		ID:        dbAttachment.ID,
		TicketID:  dbAttachment.TicketID,
		UserID:    dbAttachment.UserID,
		FileName:  dbAttachment.FileName,
		FileURL:   attachmentDownloadURL(dbAttachment.ID),
		MimeType:  dbAttachment.MimeType,
		SizeBytes: dbAttachment.SizeBytes,
		CreatedAt: dbAttachment.CreatedAt,
	}
}

func databaseAttachmentsToAttachments(dbAttachments []database.TicketAttachment) []Attachment {
	attachments := make([]Attachment, 0, len(dbAttachments))
	for _, dbAttachment := range dbAttachments {
		attachments = append(attachments, databaseAttachmentToAttachment(dbAttachment))
	}
	return attachments
}

type Handover struct {
	ID        uuid.UUID `json:"id"`
	TicketID  uuid.UUID `json:"ticket_id"`
	FromUser  uuid.UUID `json:"from_user"`
	ToUser    uuid.UUID `json:"to_user"`
	Status    string    `json:"status"`
	Reason    *string   `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func databaseHandoverToHandover(dbHandover database.TicketHandover) Handover {
	return Handover{
		ID:        dbHandover.ID,
		TicketID:  dbHandover.TicketID,
		FromUser:  dbHandover.FromUser,
		ToUser:    dbHandover.ToUser,
		Status:    dbHandover.Status,
		Reason:    nullStringPtr(dbHandover.Reason),
		CreatedAt: dbHandover.CreatedAt,
		UpdatedAt: dbHandover.UpdatedAt,
	}
}

func databaseHandoversToHandovers(dbHandovers []database.TicketHandover) []Handover {
	handovers := make([]Handover, 0, len(dbHandovers))
	for _, dbHandover := range dbHandovers {
		handovers = append(handovers, databaseHandoverToHandover(dbHandover))
	}
	return handovers
}

type RoutingRule struct {
	ID          uuid.UUID `json:"id"`
	AssignedTo  uuid.UUID `json:"assigned_to"`
	CreatedAt   time.Time `json:"created_at"`
	Category    string    `json:"category"`
	Subcategory *string   `json:"subcategory"`
}

func databaseRoutingRuleToRoutingRule(dbRule database.RoutingRule) RoutingRule {
	return RoutingRule{
		ID:          dbRule.ID,
		AssignedTo:  dbRule.AssignedTo,
		CreatedAt:   dbRule.CreatedAt,
		Category:    dbRule.Category,
		Subcategory: nullStringPtr(dbRule.Subcategory),
	}
}

func databaseRoutingRulesToRoutingRules(dbRules []database.RoutingRule) []RoutingRule {
	rules := make([]RoutingRule, 0, len(dbRules))
	for _, dbRule := range dbRules {
		rules = append(rules, databaseRoutingRuleToRoutingRule(dbRule))
	}
	return rules
}

type VIPRouting struct {
	ID           uuid.UUID `json:"id"`
	ClientID     uuid.UUID `json:"client_id"`
	TechnicianID uuid.UUID `json:"technician_id"`
	CreatedAt    time.Time `json:"created_at"`
}

func databaseVIPRoutingToVIPRouting(dbVIP database.VipRouting) VIPRouting {
	return VIPRouting{
		ID:           dbVIP.ID,
		ClientID:     dbVIP.ClientID,
		TechnicianID: dbVIP.TechnicianID,
		CreatedAt:    dbVIP.CreatedAt,
	}
}

func databaseVIPRoutingsToVIPRoutings(dbVIPs []database.VipRouting) []VIPRouting {
	vips := make([]VIPRouting, 0, len(dbVIPs))
	for _, dbVIP := range dbVIPs {
		vips = append(vips, databaseVIPRoutingToVIPRouting(dbVIP))
	}
	return vips
}

type GlobalSetting struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

func databaseGlobalSettingToGlobalSetting(dbSetting database.GlobalSetting) GlobalSetting {
	return GlobalSetting{
		Key:       dbSetting.Key,
		Value:     dbSetting.Value,
		UpdatedAt: dbSetting.UpdatedAt,
	}
}

func databaseGlobalSettingsToGlobalSettings(dbSettings []database.GlobalSetting) []GlobalSetting {
	settings := make([]GlobalSetting, 0, len(dbSettings))
	for _, dbSetting := range dbSettings {
		if _, ok := allowedSettingKeys[dbSetting.Key]; !ok {
			continue
		}
		settings = append(settings, databaseGlobalSettingToGlobalSetting(dbSetting))
	}
	return settings
}

type SLASetting struct {
	PriorityLevel string    `json:"priority_level"`
	DeadlineHours int32     `json:"deadline_hours"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func databaseSLASettingToSLASetting(dbSetting database.SlaSetting) SLASetting {
	return SLASetting{
		PriorityLevel: dbSetting.PriorityLevel,
		DeadlineHours: dbSetting.DeadlineHours,
		UpdatedAt:     dbSetting.UpdatedAt,
	}
}

func databaseSLASettingsToSLASettings(dbSettings []database.SlaSetting) []SLASetting {
	settings := make([]SLASetting, 0, len(dbSettings))
	for _, dbSetting := range dbSettings {
		settings = append(settings, databaseSLASettingToSLASetting(dbSetting))
	}
	return settings
}

type RoleLimit struct {
	RoleName             string    `json:"role_name"`
	MaxConcurrentTickets int32     `json:"max_concurrent_tickets"`
	UpdatedAt            time.Time `json:"updated_at"`
}

func databaseRoleSettingToRoleLimit(dbSetting database.RoleSetting) RoleLimit {
	return RoleLimit{
		RoleName:             dbSetting.RoleName,
		MaxConcurrentTickets: dbSetting.MaxConcurrentTickets,
		UpdatedAt:            dbSetting.UpdatedAt,
	}
}

func databaseRoleSettingsToRoleLimits(dbSettings []database.RoleSetting) []RoleLimit {
	limits := make([]RoleLimit, 0, len(dbSettings))
	for _, dbSetting := range dbSettings {
		limits = append(limits, databaseRoleSettingToRoleLimit(dbSetting))
	}
	return limits
}

type AuditLog struct {
	ID        uuid.UUID `json:"id"`
	TicketID  uuid.UUID `json:"ticket_id"`
	UserID    uuid.UUID `json:"user_id"`
	Action    string    `json:"action"`
	CreatedAt time.Time `json:"created_at"`
}

func databaseAuditLogToAuditLog(dbLog database.AuditLog) AuditLog {
	return AuditLog{
		ID:        dbLog.ID,
		TicketID:  dbLog.TicketID,
		UserID:    dbLog.UserID,
		Action:    dbLog.Action,
		CreatedAt: dbLog.CreatedAt,
	}
}

func databaseAuditLogsToAuditLogs(dbLogs []database.AuditLog) []AuditLog {
	logs := make([]AuditLog, 0, len(dbLogs))
	for _, dbLog := range dbLogs {
		logs = append(logs, databaseAuditLogToAuditLog(dbLog))
	}
	return logs
}

type TechnicianStats struct {
	ResolvedTickets int64 `json:"resolved_tickets"`
	ActiveTickets   int64 `json:"active_tickets"`
}

type technicianAnalyticsResponse struct {
	TechnicianStats
	Range       string          `json:"range"`
	Created     []TrendPoint    `json:"created"`
	Resolved    []TrendPoint    `json:"resolved"`
	Bottlenecks []BottleneckRow `json:"bottlenecks"`
}

func databaseTechnicianStatsToTechnicianStats(row database.GetTechnicianPerformanceRow) TechnicianStats {
	return TechnicianStats{
		ResolvedTickets: row.ResolvedTickets,
		ActiveTickets:   row.ActiveTickets,
	}
}

type WorkloadRow struct {
	ID            uuid.UUID `json:"id"`
	Email         string    `json:"email"`
	ActiveTickets int64     `json:"active_tickets"`
}

func databaseWorkloadToWorkload(rows []database.GetWorkloadDistributionRow) []WorkloadRow {
	out := make([]WorkloadRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, WorkloadRow{
			ID:            row.ID,
			Email:         row.Email,
			ActiveTickets: row.ActiveTickets,
		})
	}
	return out
}

type SlaAssigneeRow struct {
	ID            uuid.UUID `json:"id"`
	Email         string    `json:"email"`
	Cap           int64     `json:"cap"`
	ActiveTickets int64     `json:"active_tickets"`
	Breached      int64     `json:"breached"`
	AtRisk        int64     `json:"at_risk"`
	Paused        int64     `json:"paused"`
}

func databaseSlaAssigneeToSlaAssignee(rows []database.GetAssigneeSlaStatsRow) []SlaAssigneeRow {
	out := make([]SlaAssigneeRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, SlaAssigneeRow{
			ID:            row.ID,
			Email:         row.Email,
			Cap:           row.Cap,
			ActiveTickets: row.ActiveTickets,
			Breached:      row.Breached,
			AtRisk:        row.AtRisk,
			Paused:        row.Paused,
		})
	}
	return out
}

type InboxPriorityCount struct {
	Priority    string `json:"priority"`
	TicketCount int64  `json:"ticket_count"`
}

type InboxTicketRow struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Priority  string    `json:"priority"`
	CreatedAt time.Time `json:"created_at"`
}

type InboxSnapshot struct {
	Total      int64                `json:"total"`
	ByPriority []InboxPriorityCount `json:"by_priority"`
	Oldest     []InboxTicketRow     `json:"oldest"`
}

func databaseInboxSnapshot(counts []database.GetInboxPriorityCountsRow, oldest []database.GetOldestInboxTicketsRow) InboxSnapshot {
	byPriority := make([]InboxPriorityCount, 0, len(counts))
	var total int64
	for _, row := range counts {
		total += row.TicketCount
		byPriority = append(byPriority, InboxPriorityCount{
			Priority:    row.Priority,
			TicketCount: row.TicketCount,
		})
	}
	tickets := make([]InboxTicketRow, 0, len(oldest))
	for _, row := range oldest {
		tickets = append(tickets, InboxTicketRow{
			ID:        row.ID,
			Title:     row.Title,
			Priority:  row.Priority,
			CreatedAt: row.CreatedAt,
		})
	}
	return InboxSnapshot{
		Total:      total,
		ByPriority: byPriority,
		Oldest:     tickets,
	}
}

type BottleneckRow struct {
	Category    string  `json:"category"`
	Subcategory *string `json:"subcategory"`
	TicketCount int64   `json:"ticket_count"`
}

func databaseBottlenecksToBottlenecks(rows []database.GetCategoryBottlenecksRow) []BottleneckRow {
	out := make([]BottleneckRow, 0, len(rows))
	for _, row := range rows {
		item := BottleneckRow{
			Category:    row.Category,
			TicketCount: row.TicketCount,
		}
		if row.Subcategory.Valid && row.Subcategory.String != "" {
			sub := row.Subcategory.String
			item.Subcategory = &sub
		}
		out = append(out, item)
	}
	return out
}

type CategorySuggestion struct {
	Category              string   `json:"category"`
	Subcategory           *string  `json:"subcategory,omitempty"`
	CategoryConfidence    float64  `json:"category_confidence"`
	SubcategoryConfidence *float64 `json:"subcategory_confidence,omitempty"`
}

func categorySuggestionFromML(ml mlclient.CategorizeResponse) CategorySuggestion {
	return CategorySuggestion{
		Category:              ml.Category,
		Subcategory:           ml.Subcategory,
		CategoryConfidence:    ml.CategoryConfidence,
		SubcategoryConfidence: ml.SubcategoryConfidence,
	}
}
