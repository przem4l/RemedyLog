import { describe, expect, it } from "vitest";

import { can, dockItems, formatRole, getRoleLevel } from "../src/rbac";

describe("rbac", () => {
  it("capitalizes roles for display", () => {
    expect(formatRole("client")).toBe("Client");
    expect(formatRole("admin")).toBe("Admin");
  });

  it("treats unknown roles as client", () => {
    expect(getRoleLevel("nope")).toBe(10);
    expect(can("nope", "junior")).toBe(false);
  });

  it("compares roles numerically like Go middleware", () => {
    expect(can("junior", "junior")).toBe(true);
    expect(can("admin", "senior")).toBe(true);
    expect(can("client", "junior")).toBe(false);
  });

  it("builds a client dock without staff screens", () => {
    expect(dockItems("client").map((item) => item.id)).toEqual(["home", "new", "me"]);
  });

  it("adds handovers for junior and mid", () => {
    expect(dockItems("junior").map((item) => item.id)).toEqual([
      "home",
      "new",
      "handovers",
      "me",
    ]);
    expect(dockItems("mid").map((item) => item.id)).toContain("handovers");
    expect(dockItems("mid").map((item) => item.id)).not.toContain("settings");
  });

  it("adds analytics and settings for senior and admin", () => {
    expect(dockItems("senior").map((item) => item.id)).toEqual([
      "home",
      "new",
      "handovers",
      "analytics",
      "settings",
      "me",
    ]);
    expect(dockItems("admin").map((item) => item.id)).toEqual(dockItems("senior").map((item) => item.id));
  });
});
