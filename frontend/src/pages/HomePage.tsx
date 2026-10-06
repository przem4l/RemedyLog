import { useEffect, useMemo, useState } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { FilterChips } from "../components/FilterChips";
import { MetricStrip } from "../components/MetricStrip";
import { Select } from "../components/Select";
import { TicketRow } from "../components/TicketRow";
import { useConfirmAction } from "../components/useConfirmAction";
import { can } from "../rbac";
import { ticketCategoryNames, ticketPriorities, ticketStatuses } from "../tickets/catalog";
import {
  parseQueueSearch,
  queueListOptions,
  queueMetrics,
  queueSearchDebounceMs,
  queueSorts,
  writeQueueSearch,
  type QueueQuery,
  type QueueSort,
} from "../tickets/metrics";
import type { AnalyticsOverview, Ticket } from "../types/api";

const facetAll = { value: "", label: "All" };
const pageSize = 25;

export function HomePage() {
  const { user, client } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  const flash = (location.state as { flash?: string } | null)?.flash;
  const role = user?.role ?? "client";
  const search = searchParams.toString();
  const query = useMemo(() => parseQueueSearch(new URLSearchParams(search), role), [role, search]);
  const [tickets, setTickets] = useState<Ticket[] | null>(null);
  const [overview, setOverview] = useState<AnalyticsOverview | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [claimingId, setClaimingId] = useState<string | null>(null);
  const [hasMore, setHasMore] = useState(false);
  const [typed, setTyped] = useState<{ value: string; q: string } | null>(null);
  const draft = typed && typed.q === query.q ? typed.value : query.q;
  const { request, dialog } = useConfirmAction(Boolean(claimingId));

  function setQuery(patch: Partial<QueueQuery>, replace = false) {
    const next = { ...query, ...patch };
    if (patch.filter !== undefined) {
      next.assigned = "";
      next.userId = "";
      if ((query.assigned || query.userId) && patch.status === undefined) {
        next.status = "";
      }
    }
    setSearchParams(writeQueueSearch(next), { replace });
  }

  useEffect(() => {
    const next = draft.trim();
    const timer = window.setTimeout(() => {
      if (next !== query.q) {
        setSearchParams(writeQueueSearch({ ...query, q: next }), { replace: true });
      }
    }, queueSearchDebounceMs);
    return () => window.clearTimeout(timer);
  }, [draft, query, setSearchParams]);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setBusy(true);
      setError("");
      try {
        const senior = can(role, "senior") && !query.assigned && !query.userId;
        const [page, stats] = await Promise.all([
          client.listTickets(pageSize, 0, query.q, queueListOptions(query)),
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
  }, [client, query, role]);

  async function loadMore() {
    if (!tickets || busy) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      const page = await client.listTickets(
        pageSize,
        tickets.length,
        query.q,
        queueListOptions(query),
      );
      setTickets([...tickets, ...page]);
      setHasMore(page.length === pageSize);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }

  function clearSearch() {
    setTyped({ value: "", q: query.q });
    setQuery({ q: "" }, true);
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

  const hasFacets = Boolean(query.status || query.priority || query.category);
  const emptyMessage = query.q
    ? "No tickets match this search."
    : query.filter === "inbox"
      ? "No unassigned tickets to claim."
      : query.filter === "breached"
        ? "No breached tickets."
        : query.assigned || query.userId || query.filter !== "all" || hasFacets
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
        <div className="queue-facets">
          <label className="field">
            <span>Status</span>
            <Select
              value={query.status}
              onChange={(next) => setQuery({ status: next })}
              options={[facetAll, ...ticketStatuses.map((name) => ({ value: name, label: name }))]}
            />
          </label>
          <label className="field">
            <span>Priority</span>
            <Select
              value={query.priority}
              onChange={(next) => setQuery({ priority: next })}
              options={[
                facetAll,
                ...ticketPriorities.map((name) => ({ value: name, label: name })),
              ]}
            />
          </label>
          <label className="field">
            <span>Category</span>
            <Select
              value={query.category}
              onChange={(next) => setQuery({ category: next })}
              options={[
                facetAll,
                ...ticketCategoryNames.map((name) => ({ value: name, label: name })),
              ]}
            />
          </label>
        </div>
        <div className="queue-filters">
          <div className="field">
            <label htmlFor="queue-search">Search</label>
            <div className="queue-search-wrap">
              <input
                id="queue-search"
                type="search"
                value={draft}
                onChange={(event) => setTyped({ value: event.target.value, q: query.q })}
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
              value={query.sort}
              onChange={(next) => setQuery({ sort: next as QueueSort })}
              options={queueSorts.map((item) => ({ value: item.id, label: item.label }))}
            />
          </label>
        </div>
        <FilterChips
          value={query.filter}
          onChange={(next) => setQuery({ filter: next })}
          role={role}
          assigned={Boolean(query.assigned)}
          created={Boolean(query.userId)}
        />
      </section>
      {error ? <p className="error">{error}</p> : null}
      {tickets === null ? <p className="muted">Loading…</p> : null}
      {tickets && tickets.length === 0 && !error ? (
        <p className="muted">
          {emptyMessage}{" "}
          {query.filter === "all" && !query.q && !hasFacets && !can(role, "junior") ? (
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
