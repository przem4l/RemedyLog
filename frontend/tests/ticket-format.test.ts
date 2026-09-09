import { describe, expect, it } from "vitest";

import { formatSlaLabel, formatTicketMeta, slaKind, statusProgress } from "../src/tickets/format";
import type { Ticket } from "../src/types/api";

function ticket(overrides: Partial<Ticket> = {}): Ticket {
  return {
    id: "t1",
    created_at: "2026-09-08T10:00:00Z",
    updated_at: "2026-09-08T10:00:00Z",
    title: "Printer on floor 3",
    description: "jammed",
    status: "Open",
    user_id: "u1",
    category: "Hardware",
    subcategory: "Printer",
    priority: "High",
    is_suspended: false,
    ...overrides,
  };
}

const now = new Date("2026-09-08T12:00:00Z");

describe("ticket format", () => {
  it("maps workflow status to a 3/3 analog", () => {
    expect(statusProgress("Open")).toBe("1/3");
    expect(statusProgress("Solved")).toBe("2/3");
    expect(statusProgress("Client Approved")).toBe("2/3");
    expect(statusProgress("Closed")).toBe("3/3");
  });

  it("shows remaining SLA, breach, and paused", () => {
    expect(formatSlaLabel(ticket({ sla_deadline: "2026-09-08T15:00:00Z" }), now)).toBe("3h left");
    expect(formatSlaLabel(ticket({ sla_deadline: "2026-09-08T12:20:00Z" }), now)).toBe("20m left");
    expect(formatSlaLabel(ticket({ sla_deadline: "2026-09-08T11:00:00Z" }), now)).toBe("BREACHED");
    expect(formatSlaLabel(ticket({ is_suspended: true, sla_deadline: "2026-09-08T15:00:00Z" }), now)).toBe(
      "Paused",
    );
  });

  it("colors live SLA accent and breach danger", () => {
    expect(slaKind(ticket({ sla_deadline: "2026-09-08T15:00:00Z" }), now)).toBe("accent");
    expect(slaKind(ticket({ sla_deadline: "2026-09-08T11:00:00Z" }), now)).toBe("danger");
    expect(slaKind(ticket({ is_suspended: true, sla_deadline: "2026-09-08T15:00:00Z" }), now)).toBe("muted");
  });

  it("joins priority, category, SLA, and progress", () => {
    expect(
      formatTicketMeta(ticket({ sla_deadline: "2026-09-08T15:00:00Z" }), now),
    ).toBe("High · Hardware/Printer · 3h left · 1/3");
  });
});
