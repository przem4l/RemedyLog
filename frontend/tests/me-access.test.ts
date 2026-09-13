import { describe, expect, it } from "vitest";

import { canViewTechnician } from "../src/me/access";

describe("technician profile access", () => {
  it("matches GET technician stats: self or senior+", () => {
    expect(canViewTechnician({ id: "junior-1", role: "junior" }, "junior-1")).toBe(true);
    expect(canViewTechnician({ id: "junior-1", role: "junior" }, "mid-1")).toBe(false);
    expect(canViewTechnician({ id: "senior-1", role: "senior" }, "mid-1")).toBe(true);
  });
});
