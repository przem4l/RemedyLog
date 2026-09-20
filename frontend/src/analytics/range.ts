import type { AnalyticsBucket } from "../types/api";

export const analyticsRanges = [
  { id: "1d", label: "1 day" },
  { id: "7d", label: "7 days" },
  { id: "14d", label: "14 days" },
  { id: "30d", label: "30 days" },
  { id: "1y", label: "1 year" },
  { id: "all", label: "All time" },
] as const;

export type AnalyticsRange = (typeof analyticsRanges)[number]["id"];

export const defaultAnalyticsRange: AnalyticsRange = "14d";

const rangeIds: AnalyticsRange[] = analyticsRanges.map((item) => item.id);

export function parseAnalyticsRange(params: URLSearchParams): AnalyticsRange {
  const value = params.get("range") ?? "";
  return rangeIds.includes(value as AnalyticsRange) ? (value as AnalyticsRange) : defaultAnalyticsRange;
}

export function writeAnalyticsRange(range: AnalyticsRange): URLSearchParams {
  const params = new URLSearchParams();
  if (range !== defaultAnalyticsRange) {
    params.set("range", range);
  }
  return params;
}

export function trendMax(created: AnalyticsBucket[], resolved: AnalyticsBucket[]): number {
  return Math.max(0, ...created.map((item) => item.count), ...resolved.map((item) => item.count));
}

export function seriesTotal(series: AnalyticsBucket[]): number {
  return series.reduce((sum, item) => sum + item.count, 0);
}

export function analyticsRangeLabel(range: AnalyticsRange): string {
  return analyticsRanges.find((item) => item.id === range)?.label ?? range;
}

export function barPercent(count: number, max: number): number {
  if (max <= 0 || count <= 0) {
    return 0;
  }
  return Math.max(8, Math.round((count / max) * 100));
}

function warsawParts(
  iso: string,
  options: Intl.DateTimeFormatOptions,
): Record<string, string> {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return {};
  }
  const parts = new Intl.DateTimeFormat("en-US", { timeZone: "Europe/Warsaw", ...options }).formatToParts(date);
  return Object.fromEntries(parts.filter((part) => part.type !== "literal").map((part) => [part.type, part.value]));
}

export function formatBucketLabel(iso: string, range: AnalyticsRange): string {
  if (range === "1d") {
    const parts = warsawParts(iso, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
    return parts.hour && parts.minute ? `${parts.hour}:${parts.minute}` : "";
  }
  if (range === "1y" || range === "all") {
    const parts = warsawParts(iso, { month: "short", year: "numeric" });
    return parts.month && parts.year ? `${parts.month} ${parts.year}` : "";
  }
  const parts = warsawParts(iso, { day: "numeric", month: "short" });
  return parts.day && parts.month ? `${parts.day} ${parts.month}` : "";
}

export function showBucketLabel(index: number, total: number, _range: AnalyticsRange): boolean {
  if (total <= 8) {
    return true;
  }
  if (index === 0 || index === total - 1) {
    return true;
  }
  return index === Math.floor((total - 1) / 2);
}
