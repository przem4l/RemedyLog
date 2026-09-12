import { describe, expect, it } from "vitest";

import { canClaimTicket, canOpenTicket } from "../src/tickets/access";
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

describe("ticket access", () => {
  it("matches GET by id: owner, assignee, or senior+", () => {
    const open = ticket();
    expect(canOpenTicket(open, { id: "junior-1", role: "junior" })).toBe(false);
    expect(canOpenTicket(open, { id: "client-1", role: "client" })).toBe(true);
    expect(canOpenTicket(ticket({ assigned_to: "junior-1" }), { id: "junior-1", role: "junior" })).toBe(
      true,
    );
    expect(canOpenTicket(open, { id: "senior-1", role: "senior" })).toBe(true);
  });

  it("lets staff claim an unassigned open ticket from the queue", () => {
    expect(canClaimTicket(ticket(), { id: "junior-1", role: "junior" })).toBe(true);
    expect(canClaimTicket(ticket({ assigned_to: "mid-1" }), { id: "junior-1", role: "junior" })).toBe(
      false,
    );
    expect(canClaimTicket(ticket(), { id: "client-1", role: "client" })).toBe(false);
  });
});
