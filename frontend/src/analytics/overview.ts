import { formatBreachRate, type MetricCell } from "../tickets/metrics";
import type { AnalyticsOverview, WorkloadRow } from "../types/api";

export function overviewMetrics(overview: AnalyticsOverview): MetricCell[] {
  return [
    { label: "Total", value: String(overview.total_tickets) },
    { label: "Open", value: String(overview.open_tickets) },
    { label: "In progress", value: String(overview.in_progress_tickets) },
  ];
}

export function slaBreachCell(rate: number): MetricCell {
  return {
    label: "SLA breach",
    value: formatBreachRate(rate),
    tone: rate > 0 ? "danger" : "accent",
  };
}

export function overviewWorkload(overview: AnalyticsOverview): WorkloadRow[] {
  return overview.workload ?? [];
}
