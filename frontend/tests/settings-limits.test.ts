import { describe, expect, it } from "vitest";

import { orderedRoleLimits, roleLimitChanges } from "../src/settings/limits";

describe("role limits", () => {
  it("lists junior through admin in seed order", () => {
    expect(
      orderedRoleLimits([
        { role_name: "admin", max_concurrent_tickets: 999, updated_at: "" },
        { role_name: "junior", max_concurrent_tickets: 3, updated_at: "" },
      ]),
    ).toEqual([
      { role: "junior", limit: 3 },
      { role: "mid", limit: 0 },
      { role: "senior", limit: 0 },
      { role: "admin", limit: 999 },
    ]);
  });

  it("emits only valid changed limits", () => {
    const saved = orderedRoleLimits([
      { role_name: "junior", max_concurrent_tickets: 3, updated_at: "" },
      { role_name: "mid", max_concurrent_tickets: 5, updated_at: "" },
      { role_name: "senior", max_concurrent_tickets: 10, updated_at: "" },
      { role_name: "admin", max_concurrent_tickets: 999, updated_at: "" },
    ]);
    expect(roleLimitChanges(saved, { junior: "3", mid: "8", senior: "0", admin: "999" })).toEqual([
      { role: "mid", limit: 8 },
    ]);
  });
});
