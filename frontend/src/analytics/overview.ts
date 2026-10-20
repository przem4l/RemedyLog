import { ticketPriorities } from "../tickets/catalog";
import { formatBreachRate, type MetricCell } from "../tickets/metrics";
import type {
  AnalyticsOverview,
  BottleneckRow,
  InboxSnapshot,
  InboxTicketRow,
  SlaAssigneeRow,
  WorkloadRow,
} from "../types/api";

export function overviewMetrics(overview: AnalyticsOverview): MetricCell[] {
  return [
    {
      label: "Total",
      value: String(overview.total_tickets),
      hint: "Live tickets, trash excluded. Not the selected range.",
    },
    {
      label: "Open",
      value: String(overview.open_tickets),
      hint: "Live inbox: open and unassigned.",
    },
    {
      label: "In progress",
      value: String(overview.in_progress_tickets),
      hint: "Live assigned tickets that are still open.",
    },
    {
      label: "Resolved",
      value: String(overview.resolved_tickets),
      hint: "All-time Solved, Client Approved, or Closed.",
    },
    slaBreachCell(overview.sla_breach_rate),
  ];
}

export function slaBreachCell(rate: number): MetricCell {
  return {
    label: "SLA breach",
    value: formatBreachRate(rate),
    hint: "All-time resolved tickets that missed the deadline.",
    tone: rate > 0 ? "danger" : "accent",
  };
}

export function overviewWorkload(overview: AnalyticsOverview): WorkloadRow[] {
  return overview.workload ?? [];
}

export function overviewSla(overview: AnalyticsOverview): SlaAssigneeRow[] {
  return overview.sla_by_assignee ?? [];
}

export const emptyInbox: InboxSnapshot = {
  total: 0,
  by_priority: [],
  oldest: [],
};

export function overviewInbox(overview: AnalyticsOverview): InboxSnapshot {
  return overview.inbox ?? emptyInbox;
}

export function inboxPriorityRows(
  inbox: InboxSnapshot,
): { key: string; label: string; value: number }[] {
  const counts = new Map(inbox.by_priority.map((row) => [row.priority, row.ticket_count]));
  return ticketPriorities.map((priority) => ({
    key: priority,
    label: priority,
    value: counts.get(priority) ?? 0,
  }));
}

export const uncappedRoleLimit = 999;

export function capacityIsUncapped(cap: number): boolean {
  return cap <= 0 || cap >= uncappedRoleLimit;
}

export function capacityLoadLabel(active: number, cap: number): string {
  if (capacityIsUncapped(cap)) {
    return `${active} / —`;
  }
  return `${active} / ${cap}`;
}

export function capacityFillPercent(active: number, cap: number): number {
  if (capacityIsUncapped(cap) || active <= 0) {
    return 0;
  }
  return Math.min(100, Math.round((active / cap) * 100));
}

export function capacityBarTone(active: number, cap: number): "is-danger" | "is-warn" | "" {
  if (capacityIsUncapped(cap)) {
    return "";
  }
  if (active >= cap) {
    return "is-danger";
  }
  if (active / cap >= 0.8) {
    return "is-warn";
  }
  return "";
}

export function formatWaiting(iso: string, now = new Date()): string {
  const started = new Date(iso).getTime();
  if (Number.isNaN(started)) {
    return iso;
  }
  const minutes = Math.max(0, Math.floor((now.getTime() - started) / 60_000));
  if (minutes < 1) {
    return "<1m";
  }
  if (minutes < 60) {
    return `${minutes}m`;
  }
  const hours = Math.floor(minutes / 60);
  if (hours < 48) {
    return `${hours}h`;
  }
  return `${Math.floor(hours / 24)}d`;
}

export function inboxOldest(inbox: InboxSnapshot): InboxTicketRow[] {
  return inbox.oldest ?? [];
}

export function overviewBottlenecks(overview: AnalyticsOverview): BottleneckRow[] {
  return overview.bottlenecks ?? [];
}

export function bottleneckMax(rows: BottleneckRow[]): number {
  return Math.max(0, ...groupBottlenecks(rows).map((group) => group.total));
}

export function bottleneckBarPercent(count: number, max: number): number {
  if (max <= 0 || count <= 0) {
    return 0;
  }
  return Math.round((count / max) * 100);
}

export const subcategoryPalette = [
  "#5b8cff",
  "#3dd68c",
  "#f5c542",
  "#ff7a59",
  "#c084fc",
  "#38bdf8",
  "#fb7185",
  "#a3e635",
  "#f97316",
  "#818cf8",
  "#2dd4bf",
  "#e879f9",
];

export type CategorySegment = {
  subcategory: string | null;
  ticket_count: number;
};

export type CategoryGroup = {
  category: string;
  total: number;
  segments: CategorySegment[];
};

export function subcategoryLabel(subcategory: string | null | undefined): string {
  const value = subcategory?.trim() ?? "";
  return value || "None";
}

export function groupBottlenecks(rows: BottleneckRow[]): CategoryGroup[] {
  const groups = new Map<string, CategoryGroup>();
  for (const row of rows) {
    let group = groups.get(row.category);
    if (!group) {
      group = { category: row.category, total: 0, segments: [] };
      groups.set(row.category, group);
    }
    group.total += row.ticket_count;
    const key = row.subcategory ?? "";
    const existing = group.segments.find((item) => (item.subcategory ?? "") === key);
    if (existing) {
      existing.ticket_count += row.ticket_count;
    } else {
      group.segments.push({ subcategory: row.subcategory ?? null, ticket_count: row.ticket_count });
    }
  }
  const ordered = [...groups.values()].sort((left, right) => right.total - left.total);
  for (const group of ordered) {
    group.segments.sort((left, right) => right.ticket_count - left.ticket_count);
  }
  return ordered;
}

export function bottleneckLegend(groups: CategoryGroup[]): { label: string; color: string }[] {
  const totals = new Map<string, number>();
  for (const group of groups) {
    for (const segment of group.segments) {
      const label = subcategoryLabel(segment.subcategory);
      totals.set(label, (totals.get(label) ?? 0) + segment.ticket_count);
    }
  }
  return [...totals.entries()]
    .sort((left, right) => right[1] - left[1] || left[0].localeCompare(right[0]))
    .map(([label], index) => ({
      label,
      color: subcategoryPalette[index % subcategoryPalette.length] ?? subcategoryPalette[0],
    }));
}
