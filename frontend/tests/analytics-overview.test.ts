import { describe, expect, it } from "vitest";

import {
  bottleneckBarPercent,
  bottleneckLegend,
  bottleneckMax,
  groupBottlenecks,
  overviewBottlenecks,
  overviewMetrics,
  overviewWorkload,
  slaBreachCell,
} from "../src/analytics/overview";
import type { AnalyticsOverview } from "../src/types/api";

const overview: AnalyticsOverview = {
  total_tickets: 12,
  open_tickets: 4,
  resolved_tickets: 6,
  in_progress_tickets: 2,
  sla_breach_rate: 0,
};

describe("analytics overview", () => {
  it("maps Total, Open, In progress, and SLA breach for the strip", () => {
    expect(overviewMetrics(overview).map((cell) => `${cell.label}:${cell.value}`)).toEqual([
      "Total:12",
      "Open:4",
      "In progress:2",
      "SLA breach:0%",
    ]);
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
  });
});
