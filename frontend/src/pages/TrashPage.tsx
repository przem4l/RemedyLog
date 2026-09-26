import { useEffect, useMemo, useState } from "react";
import { useLocation, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { TicketActions } from "../components/TicketActions";
import { TicketRow } from "../components/TicketRow";
import { ticketCategoryNames, ticketPriorities, ticketStatuses } from "../tickets/catalog";
import { queueSearchDebounceMs } from "../tickets/metrics";
import { ticketActions, type TicketActionId } from "../tickets/actions";
import {
  dropTicket,
  parseTrashSearch,
  runTrashListAction,
  trashEmptyMessage,
  trashListOptions,
  trashSorts,
  writeTrashSearch,
  type TrashQuery,
  type TrashSort,
} from "../tickets/trash";
import type { Ticket } from "../types/api";

const facetAll = { value: "", label: "All" };
const pageSize = 25;

export function TrashPage() {
  const { user, client } = useAuth();
  const location = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  const inboundFlash = (location.state as { flash?: string } | null)?.flash;
  const search = searchParams.toString();
  const query = useMemo(() => parseTrashSearch(new URLSearchParams(search)), [search]);
  const [tickets, setTickets] = useState<Ticket[] | null>(null);
  const [error, setError] = useState("");
  const [actionError, setActionError] = useState("");
  const [flash, setFlash] = useState(inboundFlash ?? "");
  const [busy, setBusy] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [hasMore, setHasMore] = useState(false);
  const [typed, setTyped] = useState<{ value: string; q: string } | null>(null);
  const draft = typed && typed.q === query.q ? typed.value : query.q;
  const viewer = user ?? { id: "", role: "client" };

  function setQuery(patch: Partial<TrashQuery>, replace = false) {
    setSearchParams(writeTrashSearch({ ...query, ...patch }), { replace });
  }

  useEffect(() => {
    const next = draft.trim();
    const timer = window.setTimeout(() => {
      if (next !== query.q) {
        setSearchParams(writeTrashSearch({ ...query, q: next }), { replace: true });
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
        const page = await client.listTrash(pageSize, 0, query.q, trashListOptions(query));
        if (!cancelled) {
          setTickets(page);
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
  }, [client, query]);

  function clearSearch() {
    setTyped({ value: "", q: query.q });
    setQuery({ q: "" }, true);
  }

  async function onAction(ticket: Ticket, action: TicketActionId) {
    if (busyId) {
      return;
    }
    setBusyId(ticket.id);
    setActionError("");
    setFlash("");
    try {
      const result = await runTrashListAction({
        action,
        ticketId: ticket.id,
        restoreTicket: client.restoreTicket,
        deleteForever: client.deleteTicketForever,
      });
      if (!result.done) {
        return;
      }
      setTickets((prev) => dropTicket(prev ?? [], ticket.id));
      setFlash(result.flash);
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusyId(null);
    }
  }

  async function loadMore() {
    if (!tickets || busy || busyId) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      const page = await client.listTrash(
        pageSize,
        tickets.length,
        query.q,
        trashListOptions(query),
      );
      setTickets([...tickets, ...page]);
      setHasMore(page.length === pageSize);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="page page-app">
      <h1 className="brand">Trash</h1>
      <p className="muted">Tickets stay here for 30 days, then they are deleted for good.</p>
      {flash ? <p className="muted">{flash}</p> : null}
      <section className="queue-controls" aria-label="Trash controls">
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
            <label htmlFor="trash-search">Search</label>
            <div className="queue-search-wrap">
              <input
                id="trash-search"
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
              onChange={(next) => setQuery({ sort: next as TrashSort })}
              options={trashSorts.map((item) => ({ value: item.id, label: item.label }))}
            />
          </label>
        </div>
      </section>
      {error ? <p className="error">{error}</p> : null}
      {actionError ? <p className="error">{actionError}</p> : null}
      {tickets === null ? <p className="muted">Loading…</p> : null}
      {tickets && tickets.length === 0 && !error ? (
        <p className="muted">{trashEmptyMessage(query)}</p>
      ) : null}
      {tickets && tickets.length > 0 ? (
        <ul className="ticket-list">
          {tickets.map((ticket) => {
            const actions = ticketActions(ticket, viewer);
            return (
              <li key={ticket.id} className="trash-item">
                <TicketRow ticket={ticket} user={viewer} />
                <TicketActions
                  primary={actions.primary}
                  overflow={actions.overflow}
                  busy={busyId === ticket.id}
                  compact
                  onAction={(action) => void onAction(ticket, action)}
                />
              </li>
            );
          })}
        </ul>
      ) : null}
      {hasMore ? (
        <button
          className="pill pill-inline"
          type="button"
          disabled={busy || Boolean(busyId)}
          onClick={() => void loadMore()}
        >
          Load more
        </button>
      ) : null}
    </main>
  );
}
