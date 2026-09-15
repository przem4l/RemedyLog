import { useEffect, useState } from "react";
import { useLocation } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { TicketRow } from "../components/TicketRow";
import type { Ticket } from "../types/api";

const pageSize = 25;

export function TrashPage() {
  const { user, client } = useAuth();
  const location = useLocation();
  const flash = (location.state as { flash?: string } | null)?.flash;
  const [tickets, setTickets] = useState<Ticket[] | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [hasMore, setHasMore] = useState(false);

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

  async function loadMore() {
    if (!tickets || busy) {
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
      {tickets === null ? <p className="muted">Loading…</p> : null}
      {tickets && tickets.length === 0 && !error ? <p className="muted">Trash is empty.</p> : null}
      {tickets && tickets.length > 0 ? (
        <ul className="ticket-list">
          {tickets.map((ticket) => (
            <li key={ticket.id}>
              <TicketRow ticket={ticket} user={user ?? { id: "", role: "client" }} />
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
    </main>
  );
}
