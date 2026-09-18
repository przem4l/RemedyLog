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

export type QueueSort = "newest" | "sla" | "priority" | "updated";

export const queueSearchDebounceMs = 250;

export const queueFilters: { id: QueueFilter; label: string }[] = [
  { id: "all", label: "All" },
  { id: "mine", label: "Mine" },
  { id: "inbox", label: "Inbox" },
  { id: "paused", label: "Paused" },
];

export const queueSorts: { id: QueueSort; label: string }[] = [
  { id: "newest", label: "Newest" },
  { id: "sla", label: "SLA soonest" },
  { id: "priority", label: "Priority" },
  { id: "updated", label: "Updated" },
];

export type TicketListFilter = {
  assigned?: "me" | "none" | "any";
  suspended?: boolean;
  sort?: QueueSort;
};

export function queueFiltersFor(role: string): { id: QueueFilter; label: string }[] {
  if (!can(role, "junior")) {
    return queueFilters.filter((chip) => chip.id !== "inbox");
  }
  return queueFilters;
}

export function ticketListFilter(filter: QueueFilter): TicketListFilter {
  switch (filter) {
    case "mine":
      return { assigned: "me" };
    case "inbox":
      return { assigned: "none" };
    case "paused":
      return { suspended: true };
    default:
      return {};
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
