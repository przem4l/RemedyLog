import { can } from "../rbac";
import type { Ticket } from "../types/api";

export type TicketLifecycleId =
  "assign" | "unassign" | "suspend" | "resume" | "resolve" | "client_approve" | "close";

export type TicketActionId =
  TicketLifecycleId | "handover" | "force_assign" | "delete" | "restore" | "delete_forever";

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

  if (ticket.deleted_at) {
    if (!(owned || senior)) {
      return { primary: null, overflow: [] };
    }
    return {
      primary: { id: "restore", label: "Restore" },
      overflow: [{ id: "delete_forever", label: "Delete forever" }],
    };
  }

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
  if (staff && active && mine && !ticket.is_suspended) {
    available.push({ id: "resolve", label: "Resolve" });
    available.push({ id: "handover", label: "Handover" });
  }
  if (senior && active) {
    available.push({ id: "force_assign", label: "Force assign" });
  }
  if (owned && ticket.status === "Solved") {
    available.push({ id: "client_approve", label: "Approve" });
  }
  if (senior && ticket.status === "Client Approved") {
    available.push({ id: "close", label: "Close" });
  }
  if (owned || senior) {
    available.push({ id: "delete", label: "Delete" });
  }

  const primaryId = primaryOrder.find((id) => available.some((action) => action.id === id));
  const primary = primaryId ? (available.find((action) => action.id === primaryId) ?? null) : null;
  const overflow = available.filter((action) => action.id !== primary?.id);
  return { primary, overflow };
}

export type ConfirmActionId =
  | TicketActionId
  | "accept_handover"
  | "reject_handover"
  | "cancel_handover"
  | "reassign_handover"
  | "update_sla"
  | "update_hours"
  | "create_routing"
  | "delete_routing"
  | "create_vip"
  | "delete_vip"
  | "update_limits"
  | "create_user"
  | "update_role";

export function confirmActionCopy(id: ConfirmActionId, count?: number): string {
  if (count != null) {
    const noun = count === 1 ? "ticket" : "tickets";
    const they = count === 1 ? "It" : "They";
    switch (id) {
      case "delete":
        return `Move ${count} ${noun} to trash? ${they} will be kept for 30 days.`;
      case "restore":
        return `Restore ${count} ${noun} from trash?`;
      case "delete_forever":
        return `Permanently delete ${count} ${noun}? This cannot be undone.`;
      default:
        break;
    }
  }
  switch (id) {
    case "assign":
      return "Assign this ticket to you?";
    case "unassign":
      return "Unassign this ticket?";
    case "suspend":
      return "Suspend this ticket?";
    case "resume":
      return "Resume this ticket?";
    case "resolve":
      return "Resolve this ticket?";
    case "client_approve":
      return "Approve this ticket?";
    case "close":
      return "Close this ticket?";
    case "handover":
      return "Request a handover?";
    case "force_assign":
      return "Force-assign this ticket?";
    case "accept_handover":
      return "Accept this handover?";
    case "reject_handover":
      return "Reject this handover?";
    case "cancel_handover":
      return "Cancel this handover?";
    case "reassign_handover":
      return "Reassign this handover?";
    case "update_sla":
      return "Update SLA deadlines?";
    case "update_hours":
      return "Update business hours?";
    case "create_routing":
      return "Create this routing rule?";
    case "delete_routing":
      return "Delete this routing rule?";
    case "create_vip":
      return "Create this VIP route?";
    case "delete_vip":
      return "Delete this VIP route?";
    case "update_limits":
      return "Update role limits?";
    case "create_user":
      return "Create this user?";
    case "update_role":
      return "Change this user's role?";
    case "delete":
      return "Move this ticket to trash? It will be kept for 30 days.";
    case "restore":
      return "Restore this ticket from trash?";
    case "delete_forever":
      return "Permanently delete this ticket? This cannot be undone.";
  }
}
