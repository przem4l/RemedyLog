import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { FilterChips } from "../components/FilterChips";
import { MetricStrip } from "../components/MetricStrip";
import { Select } from "../components/Select";
import { TicketRow } from "../components/TicketRow";
import { useConfirmAction } from "../components/useConfirmAction";
import { can } from "../rbac";
import {
  queueMetrics,
  queueSearchDebounceMs,
  queueSorts,
  ticketListFilter,
  type QueueFilter,
  type QueueSort,
} from "../tickets/metrics";
import type { AnalyticsOverview, Ticket } from "../types/api";

const pageSize = 25;

export function HomePage() {
  const { user, client } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const flash = (location.state as { flash?: string } | null)?.flash;
  const role = user?.role ?? "client";
  const [tickets, setTickets] = useState<Ticket[] | null>(null);
  const [overview, setOverview] = useState<AnalyticsOverview | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [claimingId, setClaimingId] = useState<string | null>(null);
  const [hasMore, setHasMore] = useState(false);
  const [filter, setFilter] = useState<QueueFilter>("all");
  const [sort, setSort] = useState<QueueSort>("newest");
  const [draft, setDraft] = useState("");
  const [q, setQ] = useState("");
  const { request, dialog } = useConfirmAction(Boolean(claimingId));
  const activeFilter: QueueFilter = filter === "inbox" && !can(role, "junior") ? "all" : filter;

  useEffect(() => {
    const timer = window.setTimeout(() => setQ(draft.trim()), queueSearchDebounceMs);
    return () => window.clearTimeout(timer);
  }, [draft]);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setBusy(true);
      setError("");
      try {
        const senior = can(role, "senior");
        const [page, stats] = await Promise.all([
          client.listTickets(pageSize, 0, q, { ...ticketListFilter(activeFilter), sort }),
          senior ? client.analyticsOverview().catch(() => null) : Promise.resolve(null),
        ]);
        if (!cancelled) {
          setTickets(page);
          setOverview(stats);
          setHasMore(page.length === pageSize);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Something went wrong.");
          setTickets([]);
        }
      } finally {
        if (!cancelled) {
          setBusy(false);
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [activeFilter, client, q, role, sort]);

  async function loadMore() {
    if (!tickets || busy) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      const page = await client.listTickets(pageSize, tickets.length, q, {
        ...ticketListFilter(activeFilter),
        sort,
      });
      setTickets([...tickets, ...page]);
      setHasMore(page.length === pageSize);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }

  function clearSearch() {
    setDraft("");
    setQ("");
  }

  async function claim(ticketId: string) {
    if (claimingId) {
      return;
    }
    setClaimingId(ticketId);
    setError("");
    try {
      await client.updateTicket(ticketId, "assign");
      navigate(`/tickets/${ticketId}`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setClaimingId(null);
    }
  }

  const emptyMessage = q
    ? "No tickets match this search."
    : activeFilter === "inbox"
      ? "No unassigned tickets to claim."
      : activeFilter !== "all"
        ? "No tickets match this filter."
        : can(role, "junior")
          ? "Queue is empty."
          : "No tickets yet — create the first one.";

  const metrics = tickets ? queueMetrics(tickets, role, user?.id ?? "", overview) : null;

  return (
    <main className="page page-app">
      <h1 className="brand">Queue</h1>
      {flash ? <p className="muted">{flash}</p> : null}
      {metrics ? (
        <div className="queue-metrics">
          <MetricStrip cells={metrics} />
        </div>
      ) : null}
      <section className="queue-controls" aria-label="Queue controls">
        <div className="queue-filters">
          <div className="field">
            <label htmlFor="queue-search">Search</label>
            <div className="queue-search-wrap">
              <input
                id="queue-search"
                type="search"
                value={draft}
                onChange={(event) => setDraft(event.target.value)}
                autoComplete="off"
                spellCheck={false}
              />
              {draft ? (
                <button
                  className="queue-search-clear"
                  type="button"
                  onClick={clearSearch}
                  aria-label="Clear search"
                >
                  ×
                </button>
              ) : null}
            </div>
          </div>
          <label className="field">
            <span>Sort</span>
            <Select
              value={sort}
              onChange={(next) => setSort(next as QueueSort)}
              options={queueSorts.map((item) => ({ value: item.id, label: item.label }))}
            />
          </label>
        </div>
        <FilterChips value={activeFilter} onChange={setFilter} role={role} />
      </section>
      {error ? <p className="error">{error}</p> : null}
      {tickets === null ? <p className="muted">Loading…</p> : null}
      {tickets && tickets.length === 0 && !error ? (
        <p className="muted">
          {emptyMessage}{" "}
          {filter === "all" && !q && !can(role, "junior") ? (
            <Link className="link" to="/tickets/new">
              New ticket
            </Link>
          ) : null}
        </p>
      ) : null}
      {tickets && tickets.length > 0 ? (
        <ul className="ticket-list">
          {tickets.map((ticket) => (
            <li key={ticket.id}>
              <TicketRow
                ticket={ticket}
                user={user ?? { id: "", role: "client" }}
                busy={claimingId === ticket.id}
                onClaim={() => request("assign", () => void claim(ticket.id))}
              />
            </li>
          ))}
        </ul>
      ) : null}
      {hasMore ? (
        <button
          className="pill pill-inline"
          type="button"
          disabled={busy}
          onClick={() => void loadMore()}
        >
          Load more
        </button>
      ) : null}
      {dialog}
    </main>
  );
}
