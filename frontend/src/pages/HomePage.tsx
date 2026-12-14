import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { FilterChips } from "../components/FilterChips";
import { MetricStrip } from "../components/MetricStrip";
import { Select } from "../components/Select";
import { TicketRow } from "../components/TicketRow";
import { useConfirmAction } from "../components/useConfirmAction";
import { focusFirstField } from "../components/focus";
import { can } from "../rbac";
import { canTrashTicket, hasTrashableTicket } from "../tickets/access";
import { ticketCategoryNames, ticketPriorities, ticketStatuses } from "../tickets/catalog";
import {
  parseQueueSearch,
  queueCountText,
  queueListOptions,
  queueMetrics,
  queuePageSize,
  queuePollLimit,
  queuePollMs,
  queueSearchDebounceMs,
  queueSorts,
  queueTicketsAfterPoll,
  shouldSkipQueuePoll,
  writeQueueSearch,
  type QueueQuery,
  type QueueSort,
} from "../tickets/metrics";
import {
  bulkActionFlash,
  dropBulkSuccess,
  pruneSelected,
  runConfirmedBulkCalls,
} from "../tickets/bulk";
import type { AnalyticsOverview, Ticket } from "../types/api";

const facetAll = { value: "", label: "All" };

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
  const [selected, setSelected] = useState<string[]>([]);
  const [picking, setPicking] = useState(false);
  const [actionFlash, setActionFlash] = useState("");
  const [hasMore, setHasMore] = useState(false);
  // Announced count: set on user-driven loads only, so silent polls stay quiet.
  const [countText, setCountText] = useState("");
  const [typed, setTyped] = useState<{ value: string; q: string } | null>(null);
  const draft = typed && typed.q === query.q ? typed.value : query.q;
  const { request, dialog } = useConfirmAction(Boolean(claimingId) || busy);
  const ticketsRef = useRef(tickets);
  const busyRef = useRef(false);
  const searchRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const pickRef = useRef<HTMLButtonElement>(null);
  const cancelPickRef = useRef<HTMLButtonElement>(null);
  const wasPicking = useRef(false);

  useEffect(() => {
    ticketsRef.current = tickets;
  }, [tickets]);

  // Entering or leaving select mode swaps the head buttons; keep focus off <body>.
  useEffect(() => {
    if (picking) {
      focusFirstField(listRef.current, cancelPickRef.current);
    } else if (wasPicking.current) {
      (pickRef.current ?? searchRef.current)?.focus();
    }
    wasPicking.current = picking;
  }, [picking]);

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
    let intervalId = 0;
    let seq = 0;

    async function load(silent: boolean) {
      if (silent && shouldSkipQueuePoll(document.hidden, busyRef.current)) {
        return;
      }
      const id = ++seq;
      if (!silent) {
        busyRef.current = true;
        setBusy(true);
        setError("");
      }
      try {
        const senior = can(role, "senior") && !query.assigned && !query.userId;
        const loaded = ticketsRef.current?.length ?? 0;
        const limit = silent ? queuePollLimit(loaded) : queuePageSize;
        const [page, stats] = await Promise.all([
          client.listTickets(limit, 0, query.q, queueListOptions(query)),
          senior ? client.analyticsOverview().catch(() => null) : Promise.resolve(null),
        ]);
        if (cancelled || id !== seq) {
          return;
        }
        setTickets(queueTicketsAfterPoll(ticketsRef.current, page, silent));
        setOverview(stats);
        setHasMore(page.length === limit);
        if (!silent) {
          setCountText(queueCountText(page.length, page.length === limit));
        }
      } catch (err) {
        if (cancelled || id !== seq) {
          return;
        }
        const kept = queueTicketsAfterPoll(ticketsRef.current, null, silent);
        if (silent) {
          setTickets(kept);
          return;
        }
        setError(err instanceof ApiError ? err.message : "Something went wrong.");
        setTickets(kept);
      } finally {
        if (!silent && !cancelled && id === seq) {
          busyRef.current = false;
          setBusy(false);
        }
      }
    }

    function stopPoll() {
      if (intervalId) {
        window.clearInterval(intervalId);
        intervalId = 0;
      }
    }

    function startPoll() {
      stopPoll();
      if (document.hidden) {
        return;
      }
      intervalId = window.setInterval(() => {
        void load(true);
      }, queuePollMs);
    }

    function onVisibility() {
      if (document.hidden) {
        stopPoll();
        return;
      }
      void load(true);
      startPoll();
    }

    void load(false).finally(() => {
      if (!cancelled) {
        startPoll();
      }
    });
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      cancelled = true;
      stopPoll();
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [client, query, role]);

  async function loadMore() {
    if (!tickets || busy) {
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setError("");
    try {
      const page = await client.listTickets(
        queuePageSize,
        tickets.length,
        query.q,
        queueListOptions(query),
      );
      setTickets([...tickets, ...page]);
      setHasMore(page.length === queuePageSize);
      setCountText(queueCountText(tickets.length + page.length, page.length === queuePageSize));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  function clearSearch() {
    setTyped({ value: "", q: query.q });
    setQuery({ q: "" }, true);
    searchRef.current?.focus();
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

  function stopPicking() {
    setPicking(false);
    setSelected([]);
  }

  function toggleSelected(id: string, checked: boolean) {
    setSelected((prev) => {
      if (checked) {
        return prev.includes(id) ? prev : [...prev, id];
      }
      return prev.filter((item) => item !== id);
    });
  }

  async function bulkTrash() {
    const ids = pruneSelected(selected, trashableIds);
    if (!ids.length || claimingId) {
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setError("");
    setActionFlash("");
    try {
      const result = await runConfirmedBulkCalls(true, ids, (id) => client.deleteTicket(id));
      if (!result) {
        return;
      }
      const remaining = dropBulkSuccess(tickets ?? [], result.ok);
      const done = new Set(result.ok);
      setTickets(remaining);
      setCountText(queueCountText(remaining.length, hasMore));
      setSelected((prev) => prev.filter((id) => !done.has(id)));
      if (!hasTrashableTicket(remaining, viewer)) {
        setPicking(false);
        setSelected([]);
      }
      setActionFlash(bulkActionFlash("delete", result));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      busyRef.current = false;
      setBusy(false);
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
  const viewer = user ?? { id: "", role: "client" };
  // Junior/mid may trash only tickets they created; the API still guards each call.
  const trashableIds = (tickets ?? [])
    .filter((ticket) => canTrashTicket(ticket, viewer))
    .map((ticket) => ticket.id);
  const visibleSelected = pruneSelected(selected, trashableIds);

  const allVisibleSelected =
    trashableIds.length > 0 && visibleSelected.length === trashableIds.length;

  return (
    <main className="page page-app">
      <div className="page-head">
        <h1 className="queue-title">Queue</h1>
        {picking ? (
          <div className="page-head-actions">
            <button
              className="pill ticket-create-submit pill-danger pill-solid"
              type="button"
              disabled={busy || Boolean(claimingId) || visibleSelected.length === 0}
              onClick={() => request("delete", () => void bulkTrash(), visibleSelected.length)}
            >
              Move {visibleSelected.length} to trash
            </button>
            <button
              className="pill pill-inline"
              type="button"
              disabled={trashableIds.length === 0}
              onClick={() => setSelected(allVisibleSelected ? [] : trashableIds)}
            >
              Select visible
            </button>
            <button
              ref={cancelPickRef}
              className="pill pill-inline"
              type="button"
              onClick={stopPicking}
            >
              Cancel
            </button>
          </div>
        ) : trashableIds.length > 0 ? (
          <button
            ref={pickRef}
            className="pill pill-inline pill-danger"
            type="button"
            disabled={busy || Boolean(claimingId)}
            onClick={() => setPicking(true)}
          >
            Select to trash
          </button>
        ) : null}
      </div>
      {flash ? (
        <p className="muted" role="status">
          {flash}
        </p>
      ) : null}
      {actionFlash ? (
        <p className="muted" role="status">
          {actionFlash}
        </p>
      ) : null}
      {metrics ? (
        <div className="queue-metrics">
          <MetricStrip cells={metrics} />
        </div>
      ) : null}
      <section className="queue-controls" aria-label="Queue controls">
        <div className="queue-toolbar">
          <div className="queue-search field">
            <label htmlFor="queue-search">Search</label>
            <div className="queue-search-wrap">
              <input
                ref={searchRef}
                id="queue-search"
                type="search"
                value={draft}
                placeholder="Search tickets"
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
          <div className="queue-chips">
            <FilterChips
              value={query.filter}
              onChange={(next) => setQuery({ filter: next })}
              role={role}
              assigned={Boolean(query.assigned)}
              created={Boolean(query.userId)}
            />
          </div>
        </div>
        <div className="queue-facets">
          <label className="field">
            <span>Status</span>
            <Select
              label="Status"
              value={query.status}
              onChange={(next) => setQuery({ status: next })}
              options={[facetAll, ...ticketStatuses.map((name) => ({ value: name, label: name }))]}
            />
          </label>
          <label className="field">
            <span>Priority</span>
            <Select
              label="Priority"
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
              label="Category"
              value={query.category}
              onChange={(next) => setQuery({ category: next })}
              options={[
                facetAll,
                ...ticketCategoryNames.map((name) => ({ value: name, label: name })),
              ]}
            />
          </label>
          <label className="field">
            <span>Sort</span>
            <Select
              label="Sort"
              value={query.sort}
              onChange={(next) => setQuery({ sort: next as QueueSort })}
              options={queueSorts.map((item) => ({ value: item.id, label: item.label }))}
            />
          </label>
        </div>
      </section>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
      {tickets === null ? (
        <p className="muted" role="status">
          Loading…
        </p>
      ) : null}
      {/* Always mounted: announces result counts after search or filter changes. */}
      <p className="visually-hidden" role="status">
        {tickets && !error ? countText : ""}
      </p>
      {tickets && tickets.length === 0 && !error ? (
        <p className="queue-empty muted" role="status">
          {emptyMessage}{" "}
          {query.filter === "all" && !query.q && !hasFacets && !can(role, "junior") ? (
            <Link className="link" to="/tickets/new">
              New ticket
            </Link>
          ) : null}
        </p>
      ) : null}
      {tickets && tickets.length > 0 ? (
        <ul className="ticket-list" ref={listRef}>
          {tickets.map((ticket) => (
            <li key={ticket.id} className={picking ? "ticket-pick" : undefined}>
              <TicketRow
                ticket={ticket}
                user={viewer}
                busy={claimingId === ticket.id}
                onClaim={picking ? undefined : () => request("assign", () => void claim(ticket.id))}
              />
              {picking && canTrashTicket(ticket, viewer) ? (
                <label className="ticket-check">
                  <input
                    type="checkbox"
                    checked={selected.includes(ticket.id)}
                    onChange={(event) => toggleSelected(ticket.id, event.target.checked)}
                    aria-label={`Select ${ticket.title}`}
                  />
                </label>
              ) : picking ? (
                <span className="ticket-check-spacer" aria-hidden="true" />
              ) : null}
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
