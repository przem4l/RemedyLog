import { can } from "../rbac";
import type { AnalyticsOverview, Ticket } from "../types/api";
import { ticketCategoryNames, ticketPriorities, ticketStatuses } from "./catalog";

export type MetricCell = {
  label: string;
  value: string;
  hint?: string;
  tone?: "default" | "accent" | "danger" | "muted" | "warn";
};

export function formatBreachRate(rate: number): string {
  return `${Math.round(rate)}%`;
}

export type QueueFilter = "all" | "mine" | "inbox" | "paused" | "breached";

export type QueueSort = "newest" | "sla" | "priority" | "updated";

export const queueSearchDebounceMs = 250;
export const queuePollMs = 20_000;
export const queuePageSize = 25;
export const queuePollMax = 100;

export const queueFilters: { id: QueueFilter; label: string }[] = [
  { id: "all", label: "All" },
  { id: "mine", label: "Mine" },
  { id: "inbox", label: "Inbox" },
  { id: "paused", label: "Paused" },
  { id: "breached", label: "Breached" },
];

export const queueSorts: { id: QueueSort; label: string }[] = [
  { id: "newest", label: "Newest" },
  { id: "sla", label: "SLA soonest" },
  { id: "priority", label: "Priority" },
  { id: "updated", label: "Updated" },
];

export type TicketListFilter = {
  assigned?: "me" | "none" | "any" | string;
  userId?: string;
  suspended?: boolean;
  breached?: boolean;
  sort?: string;
  status?: string;
  priority?: string;
  category?: string;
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
    case "breached":
      return { breached: true };
    default:
      return {};
  }
}

export type QueueQuery = {
  q: string;
  filter: QueueFilter;
  assigned: string;
  userId: string;
  sort: QueueSort;
  status: string;
  priority: string;
  category: string;
};

const queueFilterIds: QueueFilter[] = ["all", "mine", "inbox", "paused", "breached"];
const queueSortIds: QueueSort[] = ["newest", "sla", "priority", "updated"];

function pickAllowed(value: string, allowed: readonly string[], fallback: string): string {
  return allowed.includes(value) ? value : fallback;
}

const technicianIdPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function parseQueueSearch(params: URLSearchParams, role: string): QueueQuery {
  let filter = pickAllowed(params.get("filter") ?? "", queueFilterIds, "all") as QueueFilter;
  if (filter === "inbox" && !can(role, "junior")) {
    filter = "all";
  }
  const assignedRaw = (params.get("assigned") ?? "").trim();
  const assigned = technicianIdPattern.test(assignedRaw) ? assignedRaw : "";
  const userIdRaw = (params.get("user_id") ?? "").trim();
  const userId = technicianIdPattern.test(userIdRaw) ? userIdRaw : "";
  return {
    q: (params.get("q") ?? "").trim(),
    filter: assigned || userId ? "all" : filter,
    assigned,
    userId,
    sort: pickAllowed(params.get("sort") ?? "", queueSortIds, "newest") as QueueSort,
    status: pickAllowed(params.get("status") ?? "", ticketStatuses, ""),
    priority: pickAllowed(params.get("priority") ?? "", ticketPriorities, ""),
    category: pickAllowed(params.get("category") ?? "", ticketCategoryNames, ""),
  };
}

export function writeQueueSearch(query: QueueQuery): URLSearchParams {
  const params = new URLSearchParams();
  if (query.q) {
    params.set("q", query.q);
  }
  if (query.assigned) {
    params.set("assigned", query.assigned);
  } else if (query.filter !== "all") {
    params.set("filter", query.filter);
  }
  if (query.userId) {
    params.set("user_id", query.userId);
  }
  if (query.sort !== "newest") {
    params.set("sort", query.sort);
  }
  if (query.status) {
    params.set("status", query.status);
  }
  if (query.priority) {
    params.set("priority", query.priority);
  }
  if (query.category) {
    params.set("category", query.category);
  }
  return params;
}

export function queueListOptions(query: QueueQuery): TicketListFilter {
  return {
    ...(query.assigned ? { assigned: query.assigned } : ticketListFilter(query.filter)),
    ...(query.userId ? { userId: query.userId } : {}),
    sort: query.sort,
    status: query.status,
    priority: query.priority,
    category: query.category,
  };
}

export function shouldSkipQueuePoll(hidden: boolean, busy: boolean): boolean {
  return hidden || busy;
}

export function queuePollLimit(loadedCount: number): number {
  return Math.min(queuePollMax, Math.max(queuePageSize, loadedCount));
}

export function queueTicketsAfterPoll<T>(
  current: T[] | null,
  next: T[] | null,
  silent: boolean,
): T[] | null {
  if (next === null) {
    return silent ? current : [];
  }
  return next;
}

/** Result count for the queue's live region; "" when there is nothing to say. */
export function queueCountText(count: number, hasMore: boolean): string {
  if (count === 0) {
    return "";
  }
  const noun = count === 1 ? "ticket" : "tickets";
  return `${count} ${noun} shown${hasMore ? ", more available" : ""}.`;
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
