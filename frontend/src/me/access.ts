import { can } from "../rbac";
import type { Ticket } from "../types/api";

export function canViewTechnician(viewer: { id: string; role: string }, targetId: string): boolean {
  return viewer.id === targetId || can(viewer.role, "senior");
}

export function technicianQueuePath(technicianId: string): string {
  return `/?assigned=${encodeURIComponent(technicianId)}&status=Open`;
}

export function myTicketsPath(role: string): string {
  return can(role, "junior") ? "/?filter=mine" : "/";
}

export function accountHubItems(role: string): {
  id: string;
  to: string;
  label: string;
  line: string;
}[] {
  const items = [
    {
      id: "tickets",
      to: myTicketsPath(role),
      label: "Tickets",
      line: can(role, "junior") ? "Assigned tickets in the queue." : "Tickets you opened.",
    },
  ];
  if (can(role, "junior")) {
    items.push({
      id: "activity",
      to: "/account/activity",
      label: "Activity",
      line: "Volume and categories for your work.",
    });
  }
  items.push({
    id: "password",
    to: "/account/password",
    label: "Password",
    line: "Change the password on this account.",
  });
  return items;
}

export function recentTicketsFilter(role: string): {
  assigned?: "me";
  sort: "updated";
} {
  if (can(role, "junior")) {
    return { assigned: "me", sort: "updated" };
  }
  return { sort: "updated" };
}

export function profileAssignedFilter(technicianId: string): {
  assigned: string;
  sort: "updated";
} {
  return { assigned: technicianId, sort: "updated" };
}

export function splitAssignedTickets(tickets: Ticket[]): { active: Ticket[]; resolved: Ticket[] } {
  const active: Ticket[] = [];
  const resolved: Ticket[] = [];
  for (const ticket of tickets) {
    if (
      ticket.status === "Solved" ||
      ticket.status === "Client Approved" ||
      ticket.status === "Closed"
    ) {
      resolved.push(ticket);
    } else {
      active.push(ticket);
    }
  }
  return { active, resolved };
}
