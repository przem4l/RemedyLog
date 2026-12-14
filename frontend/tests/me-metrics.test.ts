import { describe, expect, it } from "vitest";

import { profileMetrics } from "../src/me/metrics";

describe("profileMetrics", () => {
  it("shows capacity for staff from role limits", () => {
    const cells = profileMetrics({ resolved_tickets: 4, active_tickets: 2 }, "junior", [
      { role_name: "junior", max_concurrent_tickets: 5, updated_at: "" },
    ]);
    expect(cells.map((cell) => `${cell.label}:${cell.value}`)).toEqual([
      "Resolved:4",
      "Active:2",
      "Capacity:2 / 5",
    ]);
  });

  it("marks full capacity as danger and hides limits for clients", () => {
    expect(
      profileMetrics({ resolved_tickets: 1, active_tickets: 5 }, "mid", [
        { role_name: "mid", max_concurrent_tickets: 5, updated_at: "" },
      ])[2],
    ).toMatchObject({ value: "5 / 5", tone: "danger" });
    expect(
      profileMetrics({ resolved_tickets: 1, active_tickets: 4 }, "mid", [
        { role_name: "mid", max_concurrent_tickets: 5, updated_at: "" },
      ])[2],
    ).toMatchObject({ value: "4 / 5", tone: "default" });
    expect(profileMetrics({ resolved_tickets: 0, active_tickets: 0 }, "client")[2]).toMatchObject({
      value: "—",
      tone: "muted",
    });
  });

  it("shows an uncapped role like Analytics does", () => {
    expect(
      profileMetrics({ resolved_tickets: 0, active_tickets: 7 }, "admin", [
        { role_name: "admin", max_concurrent_tickets: 999, updated_at: "" },
      ])[2],
    ).toMatchObject({ value: "7 / —", tone: "default" });
  });
});
