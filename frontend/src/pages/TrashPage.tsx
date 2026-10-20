import { useEffect, useMemo, useState } from "react";
import { Link, useLocation, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { TicketActions } from "../components/TicketActions";
import { TicketRow } from "../components/TicketRow";
import { useConfirmAction } from "../components/useConfirmAction";
import { ticketCategoryNames, ticketPriorities, ticketStatuses } from "../tickets/catalog";
import { queueSearchDebounceMs } from "../tickets/metrics";
import { ticketActions, type TicketActionId } from "../tickets/actions";
import {
  bulkActionFlash,
  dropBulkSuccess,
  pruneSelected,
  runConfirmedBulkCalls,
} from "../tickets/bulk";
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
  const [selected, setSelected] = useState<string[]>([]);
  const [picking, setPicking] = useState<"delete" | "restore" | null>(null);
  const [hasMore, setHasMore] = useState(false);
  const [typed, setTyped] = useState<{ value: string; q: string } | null>(null);
  const draft = typed && typed.q === query.q ? typed.value : query.q;
  const viewer = user ?? { id: "", role: "client" };
  const { request, dialog } = useConfirmAction(busy || Boolean(busyId));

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
          setTickets((prev) => prev ?? []);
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
      setSelected((prev) => prev.filter((id) => id !== ticket.id));
      setFlash(result.flash);
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusyId(null);
    }
  }

  function stopPicking() {
    setPicking(null);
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

  async function bulk(action: "restore" | "delete_forever") {
    const ids = tickets
      ? pruneSelected(
          selected,
          tickets.map((ticket) => ticket.id),
        )
      : [];
    if (!ids.length || busyId) {
      return;
    }
    setBusy(true);
    setActionError("");
    setFlash("");
    try {
      const call = action === "restore" ? client.restoreTicket : client.deleteTicketForever;
      const result = await runConfirmedBulkCalls(true, ids, (id) => call(id));
      if (!result) {
        return;
      }
      const remaining = dropBulkSuccess(tickets ?? [], result.ok);
      const done = new Set(result.ok);
      setTickets(remaining);
      setSelected((prev) => prev.filter((id) => !done.has(id)));
      if (remaining.length === 0) {
        setPicking(null);
        setSelected([]);
      }
      setFlash(bulkActionFlash(action, result));
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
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

  const visibleSelected = tickets
    ? pruneSelected(
        selected,
        tickets.map((ticket) => ticket.id),
      )
    : [];
  const allVisibleSelected =
    Boolean(tickets?.length) && visibleSelected.length === (tickets?.length ?? 0);

  return (
    <main className="page page-app">
      <div className="page-head">
        <div>
          <h1 className="queue-title">Trash</h1>
          <p className="muted">
            Tickets stay here for 30 days, then they are deleted for good.{" "}
            <Link className="link" to="/">
              Queue
            </Link>
          </p>
        </div>
        {picking ? (
          <div className="page-head-actions">
            <button
              className="pill ticket-create-submit"
              type="button"
              disabled={busy || Boolean(busyId) || visibleSelected.length === 0}
              onClick={() =>
                request(
                  picking === "restore" ? "restore" : "delete_forever",
                  () => void bulk(picking === "restore" ? "restore" : "delete_forever"),
                  visibleSelected.length,
                )
              }
            >
              Confirm
            </button>
            <button
              className="pill pill-inline"
              type="button"
              disabled={!tickets?.length}
              onClick={() =>
                setSelected(allVisibleSelected ? [] : (tickets ?? []).map((ticket) => ticket.id))
              }
            >
              Select visible
            </button>
            <button className="pill pill-inline" type="button" onClick={stopPicking}>
              Cancel
            </button>
          </div>
        ) : tickets && tickets.length > 0 ? (
          <div className="page-head-actions">
            <button
              className="pill ticket-create-submit"
              type="button"
              disabled={busy || Boolean(busyId)}
              onClick={() => setPicking("delete")}
            >
              Delete
            </button>
            <button
              className="pill ticket-create-submit pill-ok"
              type="button"
              disabled={busy || Boolean(busyId)}
              onClick={() => setPicking("restore")}
            >
              Restore
            </button>
          </div>
        ) : null}
      </div>
      {flash ? <p className="muted">{flash}</p> : null}
      <section className="queue-controls" aria-label="Trash controls">
        <div className="queue-search field">
          <label htmlFor="trash-search">Search</label>
          <div className="queue-search-wrap">
            <input
              id="trash-search"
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
        <p className="queue-empty muted">{trashEmptyMessage(query)}</p>
      ) : null}
      {tickets && tickets.length > 0 ? (
        <ul className="ticket-list">
          {tickets.map((ticket) => {
            const actions = ticketActions(ticket, viewer);
            return (
              <li key={ticket.id} className={picking ? "ticket-pick" : "trash-item"}>
                <TicketRow ticket={ticket} user={viewer} />
                {picking ? (
                  <label className="ticket-check">
                    <input
                      type="checkbox"
                      checked={selected.includes(ticket.id)}
                      onChange={(event) => toggleSelected(ticket.id, event.target.checked)}
                      aria-label={`Select ${ticket.title}`}
                    />
                  </label>
                ) : (
                  <TicketActions
                    primary={actions.primary}
                    overflow={actions.overflow}
                    busy={busy || busyId === ticket.id}
                    compact
                    onAction={(action) => void onAction(ticket, action)}
                  />
                )}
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
      {dialog}
    </main>
  );
}
