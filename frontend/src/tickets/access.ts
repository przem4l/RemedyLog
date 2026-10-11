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
