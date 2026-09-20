import { describe, expect, it } from "vitest";

import { canViewTechnician, myTicketsPath, recentTicketsFilter } from "../src/me/access";

describe("technician profile access", () => {
  it("matches GET technician stats: self or senior+", () => {
    expect(canViewTechnician({ id: "junior-1", role: "junior" }, "junior-1")).toBe(true);
    expect(canViewTechnician({ id: "junior-1", role: "junior" }, "mid-1")).toBe(false);
    expect(canViewTechnician({ id: "senior-1", role: "senior" }, "mid-1")).toBe(true);
  });
});

describe("my tickets path", () => {
  it("sends technicians to Mine and clients to the default queue", () => {
    expect(myTicketsPath("client")).toBe("/");
    expect(myTicketsPath("junior")).toBe("/?filter=mine");
    expect(myTicketsPath("senior")).toBe("/?filter=mine");
    expect(myTicketsPath("admin")).toBe("/?filter=mine");
  });
});

describe("recent tickets filter", () => {
  it("asks technicians for assigned Mine sorted by updated", () => {
    expect(recentTicketsFilter("client")).toEqual({ sort: "updated" });
    expect(recentTicketsFilter("junior")).toEqual({ assigned: "me", sort: "updated" });
    expect(recentTicketsFilter("admin")).toEqual({ assigned: "me", sort: "updated" });
  });
});
