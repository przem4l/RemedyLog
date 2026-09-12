import { useCallback, useEffect, useState } from "react";
import { useLocation, useParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { CategoryThumb } from "../components/CategoryThumb";
import { MetricStrip } from "../components/MetricStrip";
import { TicketActions } from "../components/TicketActions";
import { TicketAttachments } from "../components/TicketAttachments";
import { TicketAudit } from "../components/TicketAudit";
import { TicketThread } from "../components/TicketThread";
import { ticketActions, type TicketActionId } from "../tickets/actions";
import { isAllowedImage } from "../tickets/attachments";
import {
  formatTimestamp,
  shortId,
  ticketDetailMetrics,
} from "../tickets/format";
import type { Attachment, AuditLog, Comment, Ticket } from "../types/api";

export function TicketPage() {
  const { id } = useParams();
  const location = useLocation();
  const { client, user } = useAuth();
  const [ticket, setTicket] = useState<Ticket | null>(null);
  const [comments, setComments] = useState<Comment[]>([]);
  const [attachments, setAttachments] = useState<Attachment[]>([]);
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [error, setError] = useState("");
  const [actionError, setActionError] = useState("");
  const [commentError, setCommentError] = useState("");
  const [attachError, setAttachError] = useState("");
  const [logError, setLogError] = useState("");
  const [busy, setBusy] = useState(false);
  const [commentBusy, setCommentBusy] = useState(false);
  const [attachBusy, setAttachBusy] = useState(false);
  const [now, setNow] = useState(() => new Date());
  const flash = (location.state as { flash?: string } | null)?.flash;
  const loadFile = useCallback((fileId: string) => client.attachmentFile(fileId), [client]);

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
      setCommentError("");
      setAttachError("");
      setLogError("");
      setTicket(null);
      setComments([]);
      setAttachments([]);
      setLogs([]);
      try {
        const next = await client.getTicket(ticketId);
        if (cancelled) {
          return;
        }
        setTicket(next);
        try {
          const thread = await client.listComments(ticketId);
          if (!cancelled) {
            setComments(thread);
          }
        } catch (err) {
          if (!cancelled) {
            setCommentError(err instanceof ApiError ? err.message : "Couldn't load comments.");
          }
        }
        try {
          const files = await client.listAttachments(ticketId);
          if (!cancelled) {
            setAttachments(files);
          }
        } catch (err) {
          if (!cancelled) {
            setAttachError(err instanceof ApiError ? err.message : "Couldn't load attachments.");
          }
        }
        try {
          const audit = await client.listAuditLogs(ticketId);
          if (!cancelled) {
            setLogs(audit);
          }
        } catch (err) {
          if (!cancelled) {
            setLogError(err instanceof ApiError ? err.message : "Couldn't load audit.");
          }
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
      await refreshLogs(ticket.id);
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }

  async function onSend(content: string) {
    if (!ticket) {
      return;
    }
    setCommentBusy(true);
    setCommentError("");
    try {
      const next = await client.createComment(ticket.id, content);
      setComments((prev) => [...prev, next]);
      await refreshLogs(ticket.id);
    } catch (err) {
      setCommentError(err instanceof ApiError ? err.message : "Something went wrong.");
      throw err;
    } finally {
      setCommentBusy(false);
    }
  }

  async function onUpload(file: File) {
    if (!ticket) {
      return;
    }
    if (!isAllowedImage(file)) {
      setAttachError("Only JPEG, PNG and WEBP images are allowed");
      return;
    }
    setAttachBusy(true);
    setAttachError("");
    try {
      const next = await client.uploadAttachment(ticket.id, file);
      setAttachments((prev) => [...prev, next]);
      await refreshLogs(ticket.id);
    } catch (err) {
      setAttachError(err instanceof ApiError ? err.message : "Something went wrong.");
      throw err;
    } finally {
      setAttachBusy(false);
    }
  }

  async function refreshLogs(ticketId: string) {
    try {
      setLogs(await client.listAuditLogs(ticketId));
      setLogError("");
    } catch (err) {
      setLogError(err instanceof ApiError ? err.message : "Couldn't load audit.");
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
          <TicketThread
            comments={comments}
            userId={user?.id ?? ""}
            busy={commentBusy}
            error={commentError}
            onSend={onSend}
          />
          <TicketAttachments
            items={attachments}
            busy={attachBusy}
            error={attachError}
            onUpload={onUpload}
            loadFile={loadFile}
          />
          <TicketAudit logs={logs} userId={user?.id ?? ""} error={logError} />
        </>
      ) : null}
    </main>
  );
}
