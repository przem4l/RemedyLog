import { useEffect, useState } from "react";
import { useLocation, useParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { CategoryThumb } from "../components/CategoryThumb";
import { MetricStrip } from "../components/MetricStrip";
import { TicketActions } from "../components/TicketActions";
import { ticketActions, type TicketActionId } from "../tickets/actions";
import {
  formatTimestamp,
  shortId,
  ticketDetailMetrics,
} from "../tickets/format";
import type { Ticket } from "../types/api";

export function TicketPage() {
  const { id } = useParams();
  const location = useLocation();
  const { client, user } = useAuth();
  const [ticket, setTicket] = useState<Ticket | null>(null);
  const [error, setError] = useState("");
  const [actionError, setActionError] = useState("");
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(() => new Date());
  const flash = (location.state as { flash?: string } | null)?.flash;

  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(() => {
    if (!id) {
      return;
    }
    const ticketId = id;
    let cancelled = false;

    async function load() {
      setError("");
      setActionError("");
      setTicket(null);
      try {
        const next = await client.getTicket(ticketId);
        if (!cancelled) {
          setTicket(next);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Something went wrong.");
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client, id]);

  const category = ticket
    ? ticket.subcategory
      ? `${ticket.category}/${ticket.subcategory}`
      : ticket.category
    : "";
  const actions = ticket && user ? ticketActions(ticket, user) : null;

  async function onAction(action: TicketActionId) {
    if (!ticket || busy) {
      return;
    }
    setBusy(true);
    setActionError("");
    try {
      setTicket(await client.updateTicket(ticket.id, action));
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="page page-app">
      {flash ? <p className="muted">{flash}</p> : null}
      {error ? <p className="error">{error}</p> : null}
      {!ticket && !error ? <p className="muted">Loading…</p> : null}
      {ticket ? (
        <>
          <MetricStrip cells={ticketDetailMetrics(ticket, now)} />
          <div className="ticket-detail-head">
            <CategoryThumb category={ticket.category} />
            <div className="ticket-copy">
              <h1 className="ticket-title">
                {ticket.priority === "Critical" ? <span className="dot-critical" /> : null}
                {ticket.title}
              </h1>
              <p className="ticket-meta">{category}</p>
            </div>
          </div>
          <p className="ticket-body">{ticket.description}</p>
          <p className="ticket-meta">
            Owner {shortId(ticket.user_id)}
            {" · "}
            Assignee {ticket.assigned_to ? shortId(ticket.assigned_to) : "—"}
          </p>
          <p className="ticket-meta">
            Created {formatTimestamp(ticket.created_at)}
            {" · "}
            Updated {formatTimestamp(ticket.updated_at)}
          </p>
          {actionError ? <p className="error">{actionError}</p> : null}
          {actions ? (
            <TicketActions
              primary={actions.primary}
              overflow={actions.overflow}
              busy={busy}
              onAction={(action) => void onAction(action)}
            />
          ) : null}
        </>
      ) : null}
    </main>
  );
}
