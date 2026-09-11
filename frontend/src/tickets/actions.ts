import { can } from "../rbac";
import type { Ticket } from "../types/api";

export type TicketActionId =
  | "assign"
  | "unassign"
  | "suspend"
  | "resume"
  | "resolve"
  | "client_approve"
  | "close";

export type TicketAction = {
  id: TicketActionId;
  label: string;
};

const primaryOrder: TicketActionId[] = ["resolve", "client_approve", "close"];

function isActiveStatus(status: string): boolean {
  return status !== "Solved" && status !== "Client Approved" && status !== "Closed";
}

export function ticketActions(
  ticket: Ticket,
  user: { id: string; role: string },
): { primary: TicketAction | null; overflow: TicketAction[] } {
  const staff = can(user.role, "junior");
  const senior = can(user.role, "senior");
  const mine = ticket.assigned_to === user.id;
  const owned = ticket.user_id === user.id;
  const active = isActiveStatus(ticket.status);
  const available: TicketAction[] = [];

  if (staff && active && !ticket.assigned_to) {
    available.push({ id: "assign", label: "Assign to me" });
  }
  if (staff && active && ticket.assigned_to && (mine || senior)) {
    available.push({ id: "unassign", label: "Unassign" });
  }
  if (staff && active && mine && !ticket.is_suspended) {
    available.push({ id: "suspend", label: "Suspend" });
  }
  if (staff && active && mine && ticket.is_suspended) {
    available.push({ id: "resume", label: "Resume" });
  }
  if (active && mine && !ticket.is_suspended) {
    available.push({ id: "resolve", label: "Resolve" });
  }
  if (owned && ticket.status === "Solved") {
    available.push({ id: "client_approve", label: "Approve" });
  }
  if (senior && ticket.status === "Client Approved") {
    available.push({ id: "close", label: "Close" });
  }

  const primaryId = primaryOrder.find((id) => available.some((action) => action.id === id));
  const primary = primaryId ? (available.find((action) => action.id === primaryId) ?? null) : null;
  const overflow = available.filter((action) => action.id !== primary?.id);
  return { primary, overflow };
}
