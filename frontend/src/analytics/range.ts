import type { AnalyticsBucket } from "../types/api";

export const analyticsRanges = [
  { id: "1d", label: "1 day" },
  { id: "7d", label: "7 days" },
  { id: "14d", label: "14 days" },
  { id: "30d", label: "30 days" },
  { id: "1y", label: "1 year" },
  { id: "all", label: "All time" },
] as const;

export type AnalyticsPreset = (typeof analyticsRanges)[number]["id"];
export type AnalyticsRange = string;

export const defaultAnalyticsRange: AnalyticsPreset = "14d";

const rangeIds: AnalyticsPreset[] = analyticsRanges.map((item) => item.id);
const dayRe = /^\d{4}-\d{2}-\d{2}$/;
const periodRe = /^(\d{4}-\d{2}-\d{2}):(\d{4}-\d{2}-\d{2})$/;

export function isAnalyticsPreset(range: string): range is AnalyticsPreset {
  return rangeIds.includes(range as AnalyticsPreset);
}

export function parseCalendarDay(value: string): string | null {
  if (!dayRe.test(value)) {
    return null;
  }
  const date = new Date(`${value}T12:00:00Z`);
  if (Number.isNaN(date.getTime()) || date.toISOString().slice(0, 10) !== value) {
    return null;
  }
  return value;
}

export function splitCalendarPeriod(range: string): { from: string; to: string } | null {
  const day = parseCalendarDay(range);
  if (day) {
    return { from: day, to: day };
  }
  const match = periodRe.exec(range);
  if (!match) {
    return null;
  }
  const from = parseCalendarDay(match[1] ?? "");
  const to = parseCalendarDay(match[2] ?? "");
  if (!from || !to || to < from) {
    return null;
  }
  return { from, to };
}

export function writeCalendarPeriod(from: string, to: string): AnalyticsRange {
  const start = parseCalendarDay(from);
  const end = parseCalendarDay(to);
  if (!start || !end) {
    return defaultAnalyticsRange;
  }
  if (end < start) {
    return writeCalendarPeriod(end, start);
  }
  return start === end ? start : `${start}:${end}`;
}

export function parseAnalyticsRange(params: URLSearchParams): AnalyticsRange {
  const value = params.get("range") ?? "";
  if (isAnalyticsPreset(value) || splitCalendarPeriod(value)) {
    return value;
  }
  return defaultAnalyticsRange;
}

export function writeAnalyticsRange(range: AnalyticsRange): URLSearchParams {
  const params = new URLSearchParams();
  if (range !== defaultAnalyticsRange) {
    params.set("range", range);
  }
  return params;
}

export function analyticsToday(now = new Date()): string {
  const parts = warsawParts(now.toISOString(), {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  });
  if (!parts.year || !parts.month || !parts.day) {
    return now.toISOString().slice(0, 10);
  }
  return `${parts.year}-${parts.month}-${parts.day}`;
}

export function inclusiveDayCount(from: string, to: string): number {
  const start = Date.parse(`${from}T00:00:00Z`);
  const end = Date.parse(`${to}T00:00:00Z`);
  if (Number.isNaN(start) || Number.isNaN(end) || end < start) {
    return 0;
  }
  return Math.round((end - start) / 86_400_000) + 1;
}

export function rangeBucketKind(range: AnalyticsRange): "hour" | "day" | "month" {
  if (range === "1d") {
    return "hour";
  }
  if (range === "1y" || range === "all") {
    return "month";
  }
  const period = splitCalendarPeriod(range);
  if (period) {
    const days = inclusiveDayCount(period.from, period.to);
    if (days <= 1) {
      return "hour";
    }
    if (days > 62) {
      return "month";
    }
    return "day";
  }
  return "day";
}

export function trendMax(created: AnalyticsBucket[], resolved: AnalyticsBucket[]): number {
  return Math.max(0, ...created.map((item) => item.count), ...resolved.map((item) => item.count));
}

export function seriesTotal(series: AnalyticsBucket[]): number {
  return series.reduce((sum, item) => item.count + sum, 0);
}

function formatDayLabel(isoDay: string): string {
  const parts = warsawParts(`${isoDay}T12:00:00Z`, {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
  return parts.day && parts.month ? `${parts.day} ${parts.month}` : isoDay;
}

export function analyticsRangeLabel(range: AnalyticsRange): string {
  const preset = analyticsRanges.find((item) => item.id === range);
  if (preset) {
    return preset.label;
  }
  const period = splitCalendarPeriod(range);
  if (!period) {
    return range;
  }
  if (period.from === period.to) {
    return formatDayLabel(period.from);
  }
  return `${formatDayLabel(period.from)} – ${formatDayLabel(period.to)}`;
}

export function barPercent(count: number, max: number): number {
  if (max <= 0 || count <= 0) {
    return 0;
  }
  return Math.max(8, Math.round((count / max) * 100));
}

function warsawParts(iso: string, options: Intl.DateTimeFormatOptions): Record<string, string> {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return {};
  }
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: "Europe/Warsaw",
    ...options,
  }).formatToParts(date);
  return Object.fromEntries(
    parts.filter((part) => part.type !== "literal").map((part) => [part.type, part.value]),
  );
}

export function formatBucketLabel(iso: string, range: AnalyticsRange): string {
  const kind = rangeBucketKind(range);
  if (kind === "hour") {
    const parts = warsawParts(iso, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
    return parts.hour && parts.minute ? `${parts.hour}:${parts.minute}` : "";
  }
  if (kind === "month") {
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
