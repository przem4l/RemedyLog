import { describe, expect, it } from "vitest";

import { ticketActions } from "../src/tickets/actions";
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

describe("ticketActions", () => {
  it("lets junior assign an unassigned open ticket", () => {
    const { primary, overflow } = ticketActions(ticket(), { id: "junior-1", role: "junior" });
    expect(primary).toBeNull();
    expect(overflow.map((action) => action.id)).toEqual(["assign"]);
  });

  it("puts Resolve first for the assignee and keeps suspend/unassign in overflow", () => {
    const { primary, overflow } = ticketActions(ticket({ assigned_to: "junior-1" }), {
      id: "junior-1",
      role: "junior",
    });
    expect(primary).toEqual({ id: "resolve", label: "Resolve" });
    expect(overflow.map((action) => action.id)).toEqual(["unassign", "suspend"]);
  });

  it("offers Approve only to the owner of a Solved ticket", () => {
    const solved = ticket({ status: "Solved", assigned_to: "junior-1" });
    expect(ticketActions(solved, { id: "client-1", role: "client" }).primary).toEqual({
      id: "client_approve",
      label: "Approve",
    });
    expect(ticketActions(solved, { id: "junior-1", role: "junior" }).primary).toBeNull();
  });

  it("lets senior close a Client Approved ticket", () => {
    const { primary, overflow } = ticketActions(ticket({ status: "Client Approved" }), {
      id: "senior-1",
      role: "senior",
    });
    expect(primary).toEqual({ id: "close", label: "Close" });
    expect(overflow).toEqual([]);
  });
});
