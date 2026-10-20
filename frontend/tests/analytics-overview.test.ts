import { describe, expect, it } from "vitest";

import {
  bottleneckBarPercent,
  bottleneckLegend,
  bottleneckMax,
  groupBottlenecks,
  overviewBottlenecks,
  overviewMetrics,
  overviewSla,
  overviewWorkload,
  slaBreachCell,
} from "../src/analytics/overview";
import { categoryCounts, netCounts, subcategoryCounts } from "../src/analytics/series";
import type { AnalyticsOverview } from "../src/types/api";

const overview: AnalyticsOverview = {
  total_tickets: 12,
  open_tickets: 4,
  resolved_tickets: 6,
  in_progress_tickets: 2,
  sla_breach_rate: 0,
};

describe("analytics overview", () => {
  it("maps live totals for the strip", () => {
    expect(overviewMetrics(overview).map((cell) => `${cell.label}:${cell.value}`)).toEqual([
      "Total:12",
      "Open:4",
      "In progress:2",
      "Resolved:6",
      "SLA breach:0%",
    ]);
    expect(overviewMetrics(overview).every((cell) => cell.hint)).toBe(true);
  });

  it("marks a zero SLA breach as accent and a positive rate as danger", () => {
    expect(slaBreachCell(0)).toMatchObject({ value: "0%", tone: "accent" });
    expect(slaBreachCell(12.4)).toMatchObject({ value: "12%", tone: "danger" });
  });

  it("returns an empty workload when the API omits the list", () => {
    expect(overviewWorkload(overview)).toEqual([]);
    expect(
      overviewWorkload({
        ...overview,
        workload: [{ id: "u1", email: "mid@ghost.local", active_tickets: 3 }],
      }),
    ).toEqual([{ id: "u1", email: "mid@ghost.local", active_tickets: 3 }]);
  });

  it("returns SLA rows when the API includes sla_by_assignee", () => {
    expect(overviewSla(overview)).toEqual([]);
    expect(
      overviewSla({
        ...overview,
        sla_by_assignee: [
          {
            id: "u1",
            email: "mid@ghost.local",
            active_tickets: 3,
            breached: 1,
            at_risk: 1,
            paused: 0,
          },
        ],
      }),
    ).toEqual([
      {
        id: "u1",
        email: "mid@ghost.local",
        active_tickets: 3,
        breached: 1,
        at_risk: 1,
        paused: 0,
      },
    ]);
  });

  it("keeps bottleneck order and scales bars to the largest count", () => {
    expect(overviewBottlenecks(overview)).toEqual([]);
    const rows = [
      { category: "Hardware", ticket_count: 5 },
      { category: "Network", ticket_count: 2 },
      { category: "Other", ticket_count: 1 },
    ];
    expect(overviewBottlenecks({ ...overview, bottlenecks: rows })).toEqual(rows);
    expect(bottleneckMax(rows)).toBe(5);
    expect(bottleneckBarPercent(5, 5)).toBe(100);
    expect(bottleneckBarPercent(2, 5)).toBe(40);
    expect(bottleneckBarPercent(0, 5)).toBe(0);
    const stacked = groupBottlenecks([
      { category: "Software", subcategory: "Outlook", ticket_count: 2 },
      { category: "Software", subcategory: "Teams", ticket_count: 1 },
      { category: "Hardware", subcategory: "Printer", ticket_count: 1 },
    ]);
    expect(stacked.map((group) => group.category)).toEqual(["Software", "Hardware"]);
    expect(stacked[0]?.total).toBe(3);
    expect(stacked[0]?.segments.map((item) => item.subcategory)).toEqual(["Outlook", "Teams"]);
    expect(
      bottleneckMax([
        { category: "Software", subcategory: "Outlook", ticket_count: 2 },
        { category: "Software", subcategory: "Teams", ticket_count: 1 },
      ]),
    ).toBe(3);
    expect(bottleneckLegend(stacked).map((item) => item.label)).toEqual([
      "Outlook",
      "Printer",
      "Teams",
    ]);
    expect(
      categoryCounts(
        stacked.flatMap((group) =>
          group.segments.map((segment) => ({
            category: group.category,
            subcategory: segment.subcategory,
            ticket_count: segment.ticket_count,
          })),
        ),
      ),
    ).toEqual([
      { key: "Software", label: "Software", value: 3 },
      { key: "Hardware", label: "Hardware", value: 1 },
    ]);
    expect(
      subcategoryCounts([
        { category: "Software", subcategory: "Outlook", ticket_count: 2 },
        { category: "Hardware", subcategory: "Printer", ticket_count: 4 },
      ]),
    ).toEqual([
      { key: "Printer", label: "Printer", value: 4 },
      { key: "Outlook", label: "Outlook", value: 2 },
    ]);
    expect(
      netCounts(
        [
          { t: "2026-10-19T00:00:00Z", count: 3 },
          { t: "2026-10-20T00:00:00Z", count: 1 },
        ],
        [
          { t: "2026-10-19T00:00:00Z", count: 1 },
          { t: "2026-10-20T00:00:00Z", count: 2 },
        ],
        "7d",
      ).map((row) => row.value),
    ).toEqual([2, -1]);
  });
});
