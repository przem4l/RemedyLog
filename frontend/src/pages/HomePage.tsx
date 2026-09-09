import { useEffect, useState } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { FilterChips } from "../components/FilterChips";
import { MetricStrip } from "../components/MetricStrip";
import { TicketRow } from "../components/TicketRow";
import { can } from "../rbac";
import { filterTickets, queueMetrics, type QueueFilter } from "../tickets/metrics";
import type { AnalyticsOverview, Ticket } from "../types/api";

const pageSize = 25;

export function HomePage() {
  const { user, client } = useAuth();
  const [tickets, setTickets] = useState<Ticket[] | null>(null);
  const [overview, setOverview] = useState<AnalyticsOverview | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [hasMore, setHasMore] = useState(false);
  const [filter, setFilter] = useState<QueueFilter>("all");

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setBusy(true);
      setError("");
      try {
        const senior = can(user?.role ?? "client", "senior");
        const [page, stats] = await Promise.all([
          client.listTickets(pageSize, 0),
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
  }, [client, user?.role]);

  async function loadMore() {
    if (!tickets || busy) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      const page = await client.listTickets(pageSize, tickets.length);
      setTickets([...tickets, ...page]);
      setHasMore(page.length === pageSize);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }

  const emptyMessage = can(user?.role ?? "client", "junior")
    ? "Queue is empty."
    : "No tickets yet — create the first one.";
  const metrics = tickets
    ? queueMetrics(tickets, user?.role ?? "client", user?.id ?? "", overview)
    : null;
  const visible = tickets ? filterTickets(tickets, filter, user?.id ?? "") : [];

  return (
    <main className="page page-app">
      <h1 className="brand">Queue</h1>
      {metrics ? <MetricStrip cells={metrics} /> : null}
      {tickets ? <FilterChips value={filter} onChange={setFilter} /> : null}
      {error ? <p className="error">{error}</p> : null}
      {tickets === null ? <p className="muted">Loading…</p> : null}
      {tickets && tickets.length === 0 && !error ? (
        <p className="muted">
          {emptyMessage}{" "}
          {!can(user?.role ?? "client", "junior") ? (
            <Link className="link" to="/tickets/new">
              New ticket
            </Link>
          ) : null}
        </p>
      ) : null}
      {tickets && tickets.length > 0 && visible.length === 0 ? (
        <p className="muted">No tickets match this filter.</p>
      ) : null}
      {visible.length > 0 ? (
        <ul className="ticket-list">
          {visible.map((ticket) => (
            <li key={ticket.id}>
              <TicketRow ticket={ticket} />
            </li>
          ))}
        </ul>
      ) : null}
      {hasMore ? (
        <button className="pill pill-inline" type="button" disabled={busy} onClick={() => void loadMore()}>
          Load more
        </button>
      ) : null}
    </main>
  );
}
