import { can } from "../rbac";
import type { AnalyticsOverview, Ticket } from "../types/api";

export type MetricCell = {
  label: string;
  value: string;
  tone?: "default" | "accent" | "danger" | "muted";
};

export function formatBreachRate(rate: number): string {
  return `${Math.round(rate)}%`;
}

export type QueueFilter = "all" | "mine" | "inbox" | "paused";

export const queueFilters: { id: QueueFilter; label: string }[] = [
  { id: "all", label: "All" },
  { id: "mine", label: "Mine" },
  { id: "inbox", label: "Inbox" },
  { id: "paused", label: "Paused" },
];

export function filterTickets(
  tickets: Ticket[],
  filter: QueueFilter,
  userId: string,
  role = "client",
): Ticket[] {
  switch (filter) {
    case "mine":
      return tickets.filter((ticket) => ticket.assigned_to === userId);
    case "inbox":
      return tickets.filter((ticket) => ticket.status === "Open" && !ticket.assigned_to);
    case "paused":
      return tickets.filter((ticket) => ticket.is_suspended);
    default:
      if (can(role, "junior") && !can(role, "senior")) {
        return tickets.filter(
          (ticket) => ticket.user_id === userId || ticket.assigned_to === userId,
        );
      }
      return tickets;
  }
}

export function queueMetrics(
  tickets: Ticket[],
  role: string,
  userId: string,
  overview?: AnalyticsOverview | null,
): MetricCell[] {
  if (can(role, "senior")) {
    const open =
      overview?.open_tickets ??
      tickets.filter((ticket) => ticket.status === "Open" && !ticket.assigned_to).length;
    const inProgress =
      overview?.in_progress_tickets ??
      tickets.filter((ticket) => ticket.status === "Open" && Boolean(ticket.assigned_to)).length;
    const rate = overview?.sla_breach_rate ?? 0;
    return [
      { label: "Open", value: String(open) },
      { label: "In progress", value: String(inProgress) },
      {
        label: "SLA breach",
        value: formatBreachRate(rate),
        tone: rate > 0 ? "danger" : "accent",
      },
    ];
  }

  if (can(role, "junior")) {
    return [
      {
        label: "Inbox",
        value: String(
          tickets.filter((ticket) => ticket.status === "Open" && !ticket.assigned_to).length,
        ),
      },
      {
        label: "Mine",
        value: String(tickets.filter((ticket) => ticket.assigned_to === userId).length),
      },
      {
        label: "Paused",
        value: String(tickets.filter((ticket) => ticket.is_suspended).length),
      },
    ];
  }

  return [
    {
      label: "Open",
      value: String(tickets.filter((ticket) => ticket.status === "Open").length),
    },
    {
      label: "Waiting approve",
      value: String(tickets.filter((ticket) => ticket.status === "Solved").length),
    },
    {
      label: "Closed",
      value: String(tickets.filter((ticket) => ticket.status === "Closed").length),
    },
  ];
}
