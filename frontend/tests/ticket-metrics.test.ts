import { describe, expect, it } from "vitest";

import {
  formatBreachRate,
  parseQueueSearch,
  queueCountText,
  queueFiltersFor,
  queueListOptions,
  queueMetrics,
  queuePageSize,
  queuePollLimit,
  queuePollMax,
  queueSorts,
  queueTicketsAfterPoll,
  shouldSkipQueuePoll,
  ticketListFilter,
  writeQueueSearch,
} from "../src/tickets/metrics";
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

describe("queue chips", () => {
  it("hides Inbox for clients", () => {
    expect(queueFiltersFor("client").map((chip) => chip.id)).toEqual([
      "all",
      "mine",
      "paused",
      "breached",
    ]);
    expect(queueFiltersFor("junior").map((chip) => chip.id)).toContain("inbox");
  });

  it("maps chips to API query params", () => {
    expect(ticketListFilter("all")).toEqual({});
    expect(ticketListFilter("mine")).toEqual({ assigned: "me" });
    expect(ticketListFilter("inbox")).toEqual({ assigned: "none" });
    expect(ticketListFilter("paused")).toEqual({ suspended: true });
    expect(ticketListFilter("breached")).toEqual({ breached: true });
  });

  it("lists sort options for the queue select", () => {
    expect(queueSorts.map((item) => item.id)).toEqual(["newest", "sla", "priority", "updated"]);
  });
});

describe("queue URL state", () => {
  it("parses Mine, High, and q and omits defaults when writing", () => {
    const parsed = parseQueueSearch(
      new URLSearchParams("q=vpn&filter=mine&priority=High"),
      "senior",
    );
    expect(parsed).toEqual({
      q: "vpn",
      filter: "mine",
      assigned: "",
      userId: "",
      sort: "newest",
      status: "",
      priority: "High",
      category: "",
    });
    expect(writeQueueSearch(parsed).toString()).toBe("q=vpn&filter=mine&priority=High");
  });

  it("treats client inbox as All and ignores invalid facets", () => {
    const parsed = parseQueueSearch(
      new URLSearchParams("filter=inbox&sort=nope&status=nope&category=nope"),
      "client",
    );
    expect(parsed.filter).toBe("all");
    expect(parsed.sort).toBe("newest");
    expect(parsed.status).toBe("");
    expect(parsed.category).toBe("");
    expect(writeQueueSearch(parsed).toString()).toBe("");
  });

  it("keeps inbox for technicians and maps list options", () => {
    const parsed = parseQueueSearch(new URLSearchParams("filter=inbox&sort=sla"), "junior");
    expect(parsed.filter).toBe("inbox");
    expect(queueListOptions(parsed)).toEqual({
      assigned: "none",
      sort: "sla",
      status: "",
      priority: "",
      category: "",
    });
  });

  it("filters the queue by technician assigned id", () => {
    const id = "11111111-1111-1111-1111-111111111111";
    const parsed = parseQueueSearch(new URLSearchParams(`assigned=${id}&filter=mine`), "senior");
    expect(parsed.assigned).toBe(id);
    expect(parsed.filter).toBe("all");
    expect(writeQueueSearch(parsed).toString()).toBe(`assigned=${id}`);
    expect(queueListOptions(parsed)).toEqual({
      assigned: id,
      sort: "newest",
      status: "",
      priority: "",
      category: "",
    });
    const fromAccount = parseQueueSearch(
      new URLSearchParams(`assigned=${id}&status=Open`),
      "senior",
    );
    expect(queueListOptions(fromAccount)).toMatchObject({ assigned: id, status: "Open" });
  });

  it("round-trips the Breached chip through the URL", () => {
    const parsed = parseQueueSearch(new URLSearchParams("filter=breached"), "senior");
    expect(parsed.filter).toBe("breached");
    expect(writeQueueSearch(parsed).toString()).toBe("filter=breached");
    expect(queueListOptions(parsed)).toEqual({
      breached: true,
      sort: "newest",
      status: "",
      priority: "",
      category: "",
    });
    const afterReload = parseQueueSearch(writeQueueSearch(parsed), "senior");
    expect(afterReload.filter).toBe("breached");
    expect(writeQueueSearch(afterReload).toString()).toBe("filter=breached");
  });

  it("keeps the current chip on poll list options after a URL round-trip", () => {
    const query = parseQueueSearch(new URLSearchParams("filter=inbox&priority=High"), "junior");
    expect(writeQueueSearch(query).toString()).toBe("filter=inbox&priority=High");
    expect(queueListOptions(query)).toEqual({
      assigned: "none",
      sort: "newest",
      status: "",
      priority: "High",
      category: "",
    });
    const afterReload = parseQueueSearch(writeQueueSearch(query), "junior");
    expect(afterReload.filter).toBe("inbox");
    expect(queueListOptions(afterReload)).toEqual(queueListOptions(query));
  });

  it("filters the queue by creator user_id", () => {
    const id = "11111111-1111-1111-1111-111111111111";
    const parsed = parseQueueSearch(new URLSearchParams(`user_id=${id}&filter=mine`), "senior");
    expect(parsed.userId).toBe(id);
    expect(parsed.filter).toBe("all");
    expect(writeQueueSearch(parsed).toString()).toBe(`user_id=${id}`);
    expect(queueListOptions(parsed)).toMatchObject({ userId: id });
  });
});

describe("queue poll", () => {
  it("skips a silent poll while the tab is hidden or a mutation is busy", () => {
    expect(shouldSkipQueuePoll(true, false)).toBe(true);
    expect(shouldSkipQueuePoll(false, true)).toBe(true);
    expect(shouldSkipQueuePoll(false, false)).toBe(false);
  });

  it("asks for at least a page and does not drop already loaded rows", () => {
    expect(queuePollLimit(0)).toBe(queuePageSize);
    expect(queuePollLimit(40)).toBe(40);
    expect(queuePollLimit(queuePollMax + 50)).toBe(queuePollMax);
  });

  it("keeps the current queue when a silent poll fails", () => {
    const current = [ticket({ id: "keep-me" })];
    expect(queueTicketsAfterPoll(current, null, true)).toBe(current);
    expect(queueTicketsAfterPoll(current, null, false)).toEqual([]);
  });

  it("replaces the queue when a poll succeeds", () => {
    const current = [ticket({ id: "old" })];
    const next = [ticket({ id: "new" })];
    expect(queueTicketsAfterPoll(current, next, true)).toBe(next);
  });
});

describe("queueCountText", () => {
  it("announces how many tickets are shown", () => {
    expect(queueCountText(1, false)).toBe("1 ticket shown.");
    expect(queueCountText(25, true)).toBe("25 tickets shown, more available.");
  });

  it("stays silent for an empty list, which has its own empty-state text", () => {
    expect(queueCountText(0, false)).toBe("");
  });
});
