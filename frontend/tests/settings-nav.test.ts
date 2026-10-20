import { describe, expect, it } from "vitest";

import { countHubLine, hoursHubLine, limitsHubLine, slaHubLine } from "../src/settings/hub";
import { settingsItems } from "../src/settings/nav";

describe("settings hub", () => {
  it("lists SLA, Hours, Routing, and Limits for senior", () => {
    expect(settingsItems("senior").map((item) => item.id)).toEqual([
      "sla",
      "hours",
      "routing",
      "limits",
    ]);
  });

  it("adds VIP and Users only for admin", () => {
    expect(settingsItems("admin").map((item) => item.id)).toEqual([
      "sla",
      "hours",
      "routing",
      "limits",
      "vip",
      "users",
    ]);
    expect(settingsItems("senior").map((item) => item.id)).not.toContain("vip");
  });
});

describe("settings hub lines", () => {
  it("summarizes SLA hours and uses a dash when empty", () => {
    expect(
      slaHubLine([
        { priority_level: "Critical", deadline_hours: 1, updated_at: "" },
        { priority_level: "High", deadline_hours: 4, updated_at: "" },
        { priority_level: "Medium", deadline_hours: 24, updated_at: "" },
      ]),
    ).toBe("Critical 1h · High 4h · Medium 24h · Low —");
  });

  it("summarizes business hours and timezone", () => {
    expect(
      hoursHubLine([
        { key: "business_hours_start", value: "09:00", updated_at: "" },
        { key: "business_hours_end", value: "17:00", updated_at: "" },
        { key: "business_timezone", value: "Europe/Warsaw", updated_at: "" },
      ]),
    ).toBe("09:00–17:00 · Europe/Warsaw");
  });

  it("summarizes junior mid and senior limits", () => {
    expect(
      limitsHubLine([
        { role_name: "junior", max_concurrent_tickets: 3, updated_at: "" },
        { role_name: "mid", max_concurrent_tickets: 5, updated_at: "" },
        { role_name: "senior", max_concurrent_tickets: 10, updated_at: "" },
        { role_name: "admin", max_concurrent_tickets: 999, updated_at: "" },
      ]),
    ).toBe("Junior 3 · Mid 5 · Senior 10");
  });

  it("counts rules mappings and accounts", () => {
    expect(countHubLine(0, "rules")).toBe("0 rules");
    expect(countHubLine(4, "mappings")).toBe("4 mappings");
    expect(countHubLine(8, "accounts")).toBe("8 accounts");
  });
});
