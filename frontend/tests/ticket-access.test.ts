import { describe, expect, it } from "vitest";

import { canClaimTicket, canOpenTicket, canWorkTicket } from "../src/tickets/access";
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
  it("lets staff open live queue tickets; clients only own or assigned", () => {
    const open = ticket();
    expect(canOpenTicket(open, { id: "junior-1", role: "junior" })).toBe(true);
    expect(canOpenTicket(open, { id: "client-1", role: "client" })).toBe(true);
    expect(canOpenTicket(open, { id: "client-2", role: "client" })).toBe(false);
    expect(
      canOpenTicket(ticket({ assigned_to: "junior-1" }), { id: "junior-1", role: "junior" }),
    ).toBe(true);
    expect(canOpenTicket(open, { id: "senior-1", role: "senior" })).toBe(true);
    expect(
      canOpenTicket(ticket({ deleted_at: "2026-01-01T00:00:00Z" }), {
        id: "junior-1",
        role: "junior",
      }),
    ).toBe(false);
  });

  it("blocks comments and files until the technician is assigned", () => {
    const open = ticket();
    expect(canWorkTicket(open, { id: "mid-1", role: "mid" })).toBe(false);
    expect(canWorkTicket(open, { id: "junior-1", role: "junior" })).toBe(false);
    expect(canWorkTicket(open, { id: "client-1", role: "client" })).toBe(true);
    expect(canWorkTicket(open, { id: "senior-1", role: "senior" })).toBe(true);
    expect(canWorkTicket(ticket({ assigned_to: "mid-1" }), { id: "mid-1", role: "mid" })).toBe(
      true,
    );
  });

  it("lets staff claim an unassigned open ticket from the queue", () => {
    expect(canClaimTicket(ticket(), { id: "junior-1", role: "junior" })).toBe(true);
    expect(
      canClaimTicket(ticket({ assigned_to: "mid-1" }), { id: "junior-1", role: "junior" }),
    ).toBe(false);
    expect(canClaimTicket(ticket(), { id: "client-1", role: "client" })).toBe(false);
  });
});
