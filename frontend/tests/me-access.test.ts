import { describe, expect, it } from "vitest";

import {
  accountHubItems,
  canViewTechnician,
  myTicketsPath,
  profileAssignedFilter,
  recentTicketsFilter,
  splitAssignedTickets,
  technicianQueuePath,
} from "../src/me/access";
import type { Ticket } from "../src/types/api";

function ticket(overrides: Partial<Ticket> = {}): Ticket {
  return {
    id: "t1",
    created_at: "",
    updated_at: "",
    title: "x",
    description: "",
    status: "Open",
    user_id: "client-1",
    category: "Hardware",
    subcategory: null,
    priority: "Low",
    is_suspended: false,
    ...overrides,
  };
}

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

  it("opens a technician's assigned tickets in the queue", () => {
    expect(technicianQueuePath("mid-1")).toBe("/?assigned=mid-1&status=Open");
  });
});

describe("account hub", () => {
  it("gives clients tickets and password", () => {
    expect(accountHubItems("client").map((item) => item.id)).toEqual(["tickets", "password"]);
    expect(accountHubItems("client")[0]?.to).toBe("/");
  });

  it("adds activity for technicians", () => {
    expect(accountHubItems("junior").map((item) => item.id)).toEqual([
      "tickets",
      "activity",
      "password",
    ]);
    expect(accountHubItems("admin").find((item) => item.id === "tickets")?.to).toBe(
      "/?filter=mine",
    );
  });
});

describe("recent tickets filter", () => {
  it("asks technicians for assigned Mine sorted by updated", () => {
    expect(recentTicketsFilter("client")).toEqual({ sort: "updated" });
    expect(recentTicketsFilter("junior")).toEqual({ assigned: "me", sort: "updated" });
    expect(recentTicketsFilter("admin")).toEqual({ assigned: "me", sort: "updated" });
  });
});

describe("profile assigned tickets", () => {
  it("filters the queue by technician id", () => {
    expect(profileAssignedFilter("mid-1")).toEqual({ assigned: "mid-1", sort: "updated" });
  });

  it("splits open work from resolved statuses", () => {
    expect(
      splitAssignedTickets([
        ticket({ id: "1", status: "Open" }),
        ticket({ id: "2", status: "Solved" }),
        ticket({ id: "3", status: "Client Approved" }),
        ticket({ id: "4", status: "Closed" }),
      ]),
    ).toEqual({
      active: [ticket({ id: "1", status: "Open" })],
      resolved: [
        ticket({ id: "2", status: "Solved" }),
        ticket({ id: "3", status: "Client Approved" }),
        ticket({ id: "4", status: "Closed" }),
      ],
    });
  });
});
