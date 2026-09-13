import { describe, expect, it } from "vitest";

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
