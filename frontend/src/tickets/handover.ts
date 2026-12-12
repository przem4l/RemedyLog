import { ApiError } from "../api/client";
import { can } from "../rbac";
import type { Handover, Ticket, User } from "../types/api";

export function handoverTargets(users: User[], myId: string): User[] {
  return users.filter((user) => user.id !== myId && can(user.role, "junior"));
}

export function forceAssignTargets(users: User[], assignedTo?: string): User[] {
  return users.filter(
    (user) => can(user.role, "junior") && (!assignedTo || user.id !== assignedTo),
  );
}

export function handoverAssignedTickets(tickets: Ticket[], userId: string): Ticket[] {
  return tickets.filter(
    (ticket) =>
      ticket.assigned_to === userId &&
      ticket.status === "Open" &&
      !ticket.is_suspended &&
      !ticket.deleted_at,
  );
}

export function handoverEligibleTickets(
  tickets: Ticket[],
  userId: string,
  pendingTicketIds: Iterable<string> = [],
): Ticket[] {
  const pending = new Set(pendingTicketIds);
  return handoverAssignedTickets(tickets, userId).filter((ticket) => !pending.has(ticket.id));
}

export function defaultHandoverTicketId(
  tickets: Ticket[],
  userId: string,
  pendingTicketIds: Iterable<string> = [],
): string {
  const assigned = handoverAssignedTickets(tickets, userId);
  const pending = new Set(pendingTicketIds);
  return assigned.find((ticket) => !pending.has(ticket.id))?.id ?? assigned[0]?.id ?? "";
}

export async function requestHandoverFromList(input: {
  ticketId: string;
  toUser: string;
  reason: string;
  pendingTicketIds?: Iterable<string>;
  createHandover: (ticketId: string, toUser: string, reason: string) => Promise<unknown>;
  listPending: () => Promise<Handover[]>;
  listAll?: () => Promise<Handover[]>;
}): Promise<{ created: boolean; mine: Handover[]; all?: Handover[] }> {
  const pending = new Set(input.pendingTicketIds ?? []);
  if (!input.ticketId || pending.has(input.ticketId)) {
    return { created: false, mine: [] };
  }
  await input.createHandover(input.ticketId, input.toUser, input.reason);
  const mine = await input.listPending();
  if (!input.listAll) {
    return { created: true, mine };
  }
  return { created: true, mine, all: await input.listAll() };
}

// After a 409 on a handover action the server may have cancelled the handover
// (resolved ticket, demoted target) or left it Pending (ticket changed, cap).
// Reload the lists so the page shows which. Returns null when err is not a 409
// or the reload fails; the caller then keeps its current lists.
export async function reloadHandoversAfterConflict(
  err: unknown,
  listPending: () => Promise<Handover[]>,
  listAll?: () => Promise<Handover[]>,
): Promise<{ mine: Handover[]; all?: Handover[] } | null> {
  if (!(err instanceof ApiError) || err.status !== 409) {
    return null;
  }
  try {
    const mine = await listPending();
    if (!listAll) {
      return { mine };
    }
    return { mine, all: await listAll() };
  } catch {
    return null;
  }
}
