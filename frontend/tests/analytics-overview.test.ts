import { describe, expect, it } from "vitest";

import { overviewMetrics, overviewWorkload, slaBreachCell } from "../src/analytics/overview";
import type { AnalyticsOverview } from "../src/types/api";

const overview: AnalyticsOverview = {
  total_tickets: 12,
  open_tickets: 4,
  resolved_tickets: 6,
  in_progress_tickets: 2,
  sla_breach_rate: 0,
};

describe("analytics overview", () => {
  it("maps Total, Open, and In progress for the strip", () => {
    expect(overviewMetrics(overview).map((cell) => `${cell.label}:${cell.value}`)).toEqual([
      "Total:12",
      "Open:4",
      "In progress:2",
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
});
