import { describe, expect, it } from "vitest";

import { filterTickets, formatBreachRate, queueMetrics } from "../src/tickets/metrics";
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

describe("queueMetrics", () => {
  it("counts client Open, Solved, and Closed from the loaded page", () => {
    const cells = queueMetrics(
      [
        ticket({ id: "1", status: "Open" }),
        ticket({ id: "2", status: "Solved" }),
        ticket({ id: "3", status: "Closed" }),
        ticket({ id: "4", status: "Open" }),
      ],
      "client",
      "client-1",
    );
    expect(cells.map((cell) => `${cell.label}:${cell.value}`)).toEqual([
      "Open:2",
      "Waiting approve:1",
      "Closed:1",
    ]);
  });

  it("counts technician inbox, mine, and paused", () => {
    const cells = queueMetrics(
      [
        ticket({ id: "1", status: "Open" }),
        ticket({ id: "2", status: "Open", assigned_to: "junior-1" }),
        ticket({ id: "3", status: "Open", assigned_to: "junior-1", is_suspended: true }),
      ],
      "junior",
      "junior-1",
    );
    expect(cells.map((cell) => `${cell.label}:${cell.value}`)).toEqual([
      "Inbox:1",
      "Mine:2",
      "Paused:1",
    ]);
  });

  it("uses analytics overview for senior Open, In progress, and SLA", () => {
    const cells = queueMetrics([], "admin", "admin-1", {
      total_tickets: 10,
      open_tickets: 4,
      resolved_tickets: 3,
      in_progress_tickets: 3,
      sla_breach_rate: 12.4,
    });
    expect(cells).toEqual([
      { label: "Open", value: "4" },
      { label: "In progress", value: "3" },
      { label: "SLA breach", value: "12%", tone: "danger" },
    ]);
  });

  it("formats a zero breach rate as accent", () => {
    expect(formatBreachRate(0)).toBe("0%");
    const cells = queueMetrics([], "senior", "s1", {
      total_tickets: 0,
      open_tickets: 0,
      resolved_tickets: 0,
      in_progress_tickets: 0,
      sla_breach_rate: 0,
    });
    expect(cells[2]).toMatchObject({ value: "0%", tone: "accent" });
  });
});

describe("filterTickets", () => {
  const rows = [
    ticket({ id: "open", status: "Open" }),
    ticket({ id: "mine", status: "Open", assigned_to: "junior-1" }),
    ticket({ id: "paused", status: "Open", assigned_to: "junior-1", is_suspended: true }),
  ];

  it("keeps the full page on All for senior and client", () => {
    expect(filterTickets(rows, "all", "junior-1").map((row) => row.id)).toEqual([
      "open",
      "mine",
      "paused",
    ]);
    expect(filterTickets(rows, "all", "junior-1", "senior").map((row) => row.id)).toEqual([
      "open",
      "mine",
      "paused",
    ]);
  });

  it("hides unassigned inbox tickets from All for junior", () => {
    expect(filterTickets(rows, "all", "junior-1", "junior").map((row) => row.id)).toEqual([
      "mine",
      "paused",
    ]);
  });

  it("filters Mine, Inbox, and Paused client-side", () => {
    expect(filterTickets(rows, "mine", "junior-1").map((row) => row.id)).toEqual([
      "mine",
      "paused",
    ]);
    expect(filterTickets(rows, "inbox", "junior-1").map((row) => row.id)).toEqual(["open"]);
    expect(filterTickets(rows, "paused", "junior-1").map((row) => row.id)).toEqual(["paused"]);
  });
});
