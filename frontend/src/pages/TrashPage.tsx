import { useEffect, useState } from "react";
import { useLocation } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { TicketActions } from "../components/TicketActions";
import { TicketRow } from "../components/TicketRow";
import { ticketActions, type TicketActionId } from "../tickets/actions";
import { dropTicket, runTrashListAction } from "../tickets/trash";
import type { Ticket } from "../types/api";

const pageSize = 25;

export function TrashPage() {
  const { user, client } = useAuth();
  const location = useLocation();
  const inboundFlash = (location.state as { flash?: string } | null)?.flash;
  const [tickets, setTickets] = useState<Ticket[] | null>(null);
  const [error, setError] = useState("");
  const [actionError, setActionError] = useState("");
  const [flash, setFlash] = useState(inboundFlash ?? "");
  const [busy, setBusy] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [hasMore, setHasMore] = useState(false);
  const viewer = user ?? { id: "", role: "client" };

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setBusy(true);
      setError("");
      try {
        const page = await client.listTrash(pageSize, 0);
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
  }, [client]);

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
      const page = await client.listTrash(pageSize, tickets.length);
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
      {error ? <p className="error">{error}</p> : null}
      {actionError ? <p className="error">{actionError}</p> : null}
      {tickets === null ? <p className="muted">Loading…</p> : null}
      {tickets && tickets.length === 0 && !error ? <p className="muted">Trash is empty.</p> : null}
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
