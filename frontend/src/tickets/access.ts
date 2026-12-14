import { can } from "../rbac";
import type { Ticket } from "../types/api";

export function canOpenTicket(ticket: Ticket, user: { id: string; role: string }): boolean {
  if (can(user.role, "junior") && !ticket.deleted_at) {
    return true;
  }
  return can(user.role, "senior") || ticket.user_id === user.id || ticket.assigned_to === user.id;
}

export function canClaimTicket(ticket: Ticket, user: { id: string; role: string }): boolean {
  return can(user.role, "junior") && ticket.status === "Open" && !ticket.assigned_to;
}

export function canWorkTicket(ticket: Ticket, user: { id: string; role: string }): boolean {
  return can(user.role, "senior") || ticket.user_id === user.id || ticket.assigned_to === user.id;
}

/** Trash and restore: owner or senior+. The API enforces the same rule; this only mirrors it. */
export function canTrashTicket(ticket: Ticket, user: { id: string; role: string }): boolean {
  return ticket.user_id === user.id || can(user.role, "senior");
}

/** Bulk select stays useful only while at least one row can still be trashed. */
export function hasTrashableTicket(
  tickets: readonly Ticket[],
  user: { id: string; role: string },
): boolean {
  return tickets.some((ticket) => canTrashTicket(ticket, user));
}
