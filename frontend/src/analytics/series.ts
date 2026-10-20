import type { AnalyticsBucket, BottleneckRow } from "../types/api";
import { groupBottlenecks, subcategoryLabel } from "./overview";
import { formatBucketLabel, type AnalyticsRange } from "./range";

export type CountRow = {
  key: string;
  label: string;
  value: number;
};

export function categoryCounts(rows: BottleneckRow[]): CountRow[] {
  return groupBottlenecks(rows).map((group) => ({
    key: group.category,
    label: group.category,
    value: group.total,
  }));
}

export function subcategoryCounts(rows: BottleneckRow[], limit = 8): CountRow[] {
  const totals = new Map<string, number>();
  for (const row of rows) {
    const label = subcategoryLabel(row.subcategory);
    totals.set(label, (totals.get(label) ?? 0) + row.ticket_count);
  }
  return [...totals.entries()]
    .sort((left, right) => right[1] - left[1] || left[0].localeCompare(right[0]))
    .slice(0, limit)
    .map(([label, value]) => ({ key: label, label, value }));
}

export function alignedBuckets(created: AnalyticsBucket[], resolved: AnalyticsBucket[]) {
  const n = Math.max(created.length, resolved.length);
  return Array.from({ length: n }, (_, index) => ({
    index,
    t: created[index]?.t ?? resolved[index]?.t ?? "",
    created: created[index]?.count ?? 0,
    resolved: resolved[index]?.count ?? 0,
  }));
}

export function netCounts(
  created: AnalyticsBucket[],
  resolved: AnalyticsBucket[],
  range: AnalyticsRange,
): CountRow[] {
  return alignedBuckets(created, resolved).map((bucket) => ({
    key: `${bucket.t}-${bucket.index}`,
    label: formatBucketLabel(bucket.t, range) || String(bucket.index + 1),
    value: bucket.created - bucket.resolved,
  }));
}
