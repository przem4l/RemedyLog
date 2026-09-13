import { describe, expect, it } from "vitest";

import { orderedSlaHours, slaHourChanges } from "../src/settings/sla";

describe("SLA settings order", () => {
  it("lists Critical through Low and keeps hours from the API", () => {
    expect(
      orderedSlaHours([
        { priority_level: "Low", deadline_hours: 40, updated_at: "" },
        { priority_level: "Critical", deadline_hours: 4, updated_at: "" },
      ]),
    ).toEqual([
      { priority: "Critical", hours: 4 },
      { priority: "High", hours: 0 },
      { priority: "Medium", hours: 0 },
      { priority: "Low", hours: 40 },
    ]);
  });

  it("emits only valid changed hours", () => {
    const saved = orderedSlaHours([
      { priority_level: "Critical", deadline_hours: 4, updated_at: "" },
      { priority_level: "High", deadline_hours: 8, updated_at: "" },
      { priority_level: "Medium", deadline_hours: 24, updated_at: "" },
      { priority_level: "Low", deadline_hours: 40, updated_at: "" },
    ]);
    expect(
      slaHourChanges(saved, { Critical: "4", High: "10", Medium: "0", Low: "40" }),
    ).toEqual([{ priority: "High", hours: 10 }]);
  });
});
