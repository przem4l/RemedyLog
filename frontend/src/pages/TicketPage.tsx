import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { CategoryThumb } from "../components/CategoryThumb";
import { ForceAssignForm } from "../components/ForceAssignForm";
import { HandoverForm } from "../components/HandoverForm";
import { TicketActions } from "../components/TicketActions";
import { TicketAttachments } from "../components/TicketAttachments";
import { TicketAudit } from "../components/TicketAudit";
import { TicketMetricChips } from "../components/TicketMetricChips";
import { TicketThread } from "../components/TicketThread";
import { focusFirstField } from "../components/focus";
import { can } from "../rbac";
import { ticketActions, type TicketActionId } from "../tickets/actions";
import { canWorkTicket } from "../tickets/access";
import { attachRejectMessage, isAllowedImage } from "../tickets/attachments";
import { forceAssignTargets, handoverTargets } from "../tickets/handover";
import { formatTimestamp } from "../tickets/format";
import { loadSection } from "../tickets/sections";
import type { Attachment, AuditLog, Comment, Ticket, User } from "../types/api";
import { formatPerson } from "../users/display";

type InlinePanel = "handover" | "force_assign";

const inlinePanelLabels: Record<InlinePanel, string> = {
  handover: "Handover",
  force_assign: "Force assign",
};

export function TicketPage() {
  const { id } = useParams();
  const location = useLocation();
  const navigate = useNavigate();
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
  const [handoverOpen, setHandoverOpen] = useState(false);
  const [forceAssignOpen, setForceAssignOpen] = useState(false);
  const [staffUsers, setStaffUsers] = useState<User[] | null>(null);
  const [handoverError, setHandoverError] = useState("");
  const [forceAssignError, setForceAssignError] = useState("");
  const [actionFlash, setActionFlash] = useState("");
  const flash = (location.state as { flash?: string } | null)?.flash;
  const loadFile = useCallback((fileId: string) => client.attachmentFile(fileId), [client]);
  const pageRef = useRef<HTMLElement>(null);
  const handoverPanelRef = useRef<HTMLDivElement>(null);
  const forceAssignPanelRef = useRef<HTMLDivElement>(null);
  const openPanel = useRef<InlinePanel | null>(null);
  const panelFocused = useRef(false);
  const returnFocusTo = useRef<InlinePanel | null>(null);

  // Inline Handover / Force assign forms: focus the first field once the form has
  // loaded, and on close return focus to the action that opened it (or the first
  // ticket action if that one is gone). Wait for !busy so the buttons are enabled.
  useEffect(() => {
    const open: InlinePanel | null = handoverOpen
      ? "handover"
      : forceAssignOpen
        ? "force_assign"
        : null;
    const previous = openPanel.current;
    openPanel.current = open;
    if (open !== previous) {
      panelFocused.current = false;
    }
    if (open) {
      returnFocusTo.current = null;
      const panel = open === "handover" ? handoverPanelRef.current : forceAssignPanelRef.current;
      if (panel && !panelFocused.current) {
        focusFirstField(panel);
        panelFocused.current = true;
      }
      return;
    }
    if (previous) {
      returnFocusTo.current = previous;
    }
    if (returnFocusTo.current && !busy) {
      const buttons = Array.from(
        pageRef.current?.querySelectorAll<HTMLButtonElement>(".ticket-actions button") ?? [],
      );
      const label = inlinePanelLabels[returnFocusTo.current];
      (buttons.find((button) => button.textContent === label) ?? buttons[0])?.focus();
      returnFocusTo.current = null;
    }
  }, [handoverOpen, forceAssignOpen, staffUsers, busy]);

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
      setHandoverOpen(false);
      setForceAssignOpen(false);
      openPanel.current = null;
      returnFocusTo.current = null;
      setHandoverError("");
      setForceAssignError("");
      setActionFlash("");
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
        // The ticket is visible, so its sections are independent: load them in
        // parallel and show each one as soon as it arrives.
        await Promise.all([
          loadSection(() => client.listComments(ticketId), "Couldn't load comments.").then(
            (result) => {
              if (cancelled) {
                return;
              }
              if (result.ok) {
                setComments(result.value);
              } else {
                setCommentError(result.error);
              }
            },
          ),
          loadSection(() => client.listAttachments(ticketId), "Couldn't load attachments.").then(
            (result) => {
              if (cancelled) {
                return;
              }
              if (result.ok) {
                setAttachments(result.value);
              } else {
                setAttachError(result.error);
              }
            },
          ),
          loadSection(() => client.listAuditLogs(ticketId), "Couldn't load audit.").then(
            (result) => {
              if (cancelled) {
                return;
              }
              if (result.ok) {
                setLogs(result.value);
              } else {
                setLogError(result.error);
              }
            },
          ),
        ]);
      } catch (err) {
        if (cancelled) {
          return;
        }
        const message = err instanceof ApiError ? err.message : "Something went wrong.";
        if (err instanceof ApiError && (err.status === 403 || err.status === 404)) {
          navigate("/", { replace: true, state: { flash: message } });
          return;
        }
        setError(message);
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client, id, navigate]);

  useEffect(() => {
    if (!can(user?.role ?? "client", "junior")) {
      return;
    }
    let cancelled = false;

    async function loadPeople() {
      try {
        const next = await client.listUsers();
        if (!cancelled) {
          setStaffUsers(next);
        }
      } catch {
        if (!cancelled) {
          setStaffUsers((prev) => prev ?? []);
        }
      }
    }

    void loadPeople();
    return () => {
      cancelled = true;
    };
  }, [client, user?.role]);

  const category = ticket
    ? ticket.subcategory
      ? `${ticket.category}/${ticket.subcategory}`
      : ticket.category
    : "";
  const actions = ticket && user ? ticketActions(ticket, user) : null;

  async function loadStaffUsers(setError: (message: string) => void) {
    if (staffUsers !== null) {
      return;
    }
    try {
      setStaffUsers(await client.listUsers());
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't load users.");
      setStaffUsers([]);
    }
  }

  async function onAction(action: TicketActionId) {
    if (!ticket || busy) {
      return;
    }
    if (action === "handover") {
      setActionFlash("");
      setHandoverError("");
      setForceAssignOpen(false);
      setHandoverOpen(true);
      await loadStaffUsers(setHandoverError);
      return;
    }
    if (action === "force_assign") {
      setActionFlash("");
      setForceAssignError("");
      setHandoverOpen(false);
      setForceAssignOpen(true);
      await loadStaffUsers(setForceAssignError);
      return;
    }
    if (action === "delete") {
      setBusy(true);
      setActionError("");
      try {
        await client.deleteTicket(ticket.id);
        navigate("/trash", { replace: true, state: { flash: "Ticket moved to trash." } });
      } catch (err) {
        setActionError(err instanceof ApiError ? err.message : "Something went wrong.");
      } finally {
        setBusy(false);
      }
      return;
    }
    if (action === "restore") {
      setBusy(true);
      setActionError("");
      try {
        setTicket(await client.restoreTicket(ticket.id));
        setActionFlash("Ticket restored.");
        await refreshLogs(ticket.id);
      } catch (err) {
        setActionError(err instanceof ApiError ? err.message : "Something went wrong.");
      } finally {
        setBusy(false);
      }
      return;
    }
    if (action === "delete_forever") {
      setBusy(true);
      setActionError("");
      try {
        await client.deleteTicketForever(ticket.id);
        navigate("/trash", { replace: true, state: { flash: "Ticket permanently deleted." } });
      } catch (err) {
        setActionError(err instanceof ApiError ? err.message : "Something went wrong.");
      } finally {
        setBusy(false);
      }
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

  async function onHandover(toUser: string, reason: string) {
    if (!ticket) {
      return;
    }
    setBusy(true);
    setHandoverError("");
    try {
      await client.createHandover(ticket.id, toUser, reason);
      setHandoverOpen(false);
      setActionFlash("Handover requested.");
    } catch (err) {
      setHandoverError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }

  async function onForceAssign(assignedTo: string) {
    if (!ticket) {
      return;
    }
    setBusy(true);
    setForceAssignError("");
    try {
      setTicket(await client.forceAssignTicket(ticket.id, assignedTo));
      setForceAssignOpen(false);
      setActionFlash("Ticket force-assigned.");
      await refreshLogs(ticket.id);
    } catch (err) {
      setForceAssignError(err instanceof ApiError ? err.message : "Something went wrong.");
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
      setAttachError(attachRejectMessage);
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
    <main className="page page-app" ref={pageRef}>
      {flash ? (
        <p className="muted" role="status">
          {flash}
        </p>
      ) : null}
      {error ? (
        <>
          <p className="error" role="alert">
            {error}
          </p>
          <Link className="link" to="/">
            Back to queue
          </Link>
        </>
      ) : null}
      {!ticket && !error ? (
        <p className="muted" role="status">
          Loading…
        </p>
      ) : null}
      {ticket ? (
        <>
          <div className="ticket-detail-head">
            <CategoryThumb category={ticket.category} />
            <div className="ticket-copy">
              <h1 className="ticket-title">
                {ticket.priority === "Critical" ? <span className="dot-critical" /> : null}
                {ticket.title}
              </h1>
            </div>
          </div>
          <div className="chip-row ticket-flags" aria-label="Ticket flags">
            <TicketMetricChips ticket={ticket} />
            <span className="chip chip-static">{category}</span>
            <span className="chip chip-static">
              {ticket.assigned_to
                ? ticket.assigned_to === user?.id
                  ? "Assigned to you"
                  : "Assigned"
                : "Unassigned"}
            </span>
          </div>
          <section className="ticket-panel" aria-label="Description">
            <p className="ticket-panel-label">Description</p>
            <p className="ticket-body">{ticket.description}</p>
          </section>
          <dl className="prop-list">
            <div className="prop-row">
              <dt>Owner</dt>
              <dd>{formatPerson(ticket.user_id, staffUsers ?? [], user?.id ?? "")}</dd>
            </div>
            <div className="prop-row">
              <dt>Assignee</dt>
              <dd>
                {ticket.assigned_to
                  ? formatPerson(ticket.assigned_to, staffUsers ?? [], user?.id ?? "")
                  : "—"}
              </dd>
            </div>
            <div className="prop-row">
              <dt>Created</dt>
              <dd>{formatTimestamp(ticket.created_at)}</dd>
            </div>
            <div className="prop-row">
              <dt>Updated</dt>
              <dd>{formatTimestamp(ticket.updated_at)}</dd>
            </div>
            {ticket.deleted_at ? (
              <div className="prop-row">
                <dt>Purge</dt>
                <dd>{formatTimestamp(ticket.purge_at ?? ticket.deleted_at)}</dd>
              </div>
            ) : null}
          </dl>
          {actionError ? (
            <p className="error" role="alert">
              {actionError}
            </p>
          ) : null}
          {actionFlash ? (
            <p className="muted" role="status">
              {actionFlash}
            </p>
          ) : null}
          {actions ? (
            <TicketActions
              primary={actions.primary}
              overflow={actions.overflow}
              busy={busy}
              compact
              onAction={(action) => void onAction(action)}
            />
          ) : null}
          {handoverOpen ? (
            staffUsers === null ? (
              <p className="muted" role="status">
                Loading…
              </p>
            ) : (
              <div className="ticket-panel" ref={handoverPanelRef}>
                <HandoverForm
                  users={handoverTargets(staffUsers, user?.id ?? "")}
                  busy={busy}
                  error={handoverError}
                  onSubmit={onHandover}
                  onCancel={() => setHandoverOpen(false)}
                />
              </div>
            )
          ) : null}
          {forceAssignOpen ? (
            staffUsers === null ? (
              <p className="muted" role="status">
                Loading…
              </p>
            ) : (
              <div className="ticket-panel" ref={forceAssignPanelRef}>
                <ForceAssignForm
                  users={forceAssignTargets(staffUsers, ticket.assigned_to)}
                  busy={busy}
                  error={forceAssignError}
                  onSubmit={onForceAssign}
                  onCancel={() => setForceAssignOpen(false)}
                />
              </div>
            )
          ) : null}
          {user && !ticket.deleted_at && !canWorkTicket(ticket, user) ? (
            <p className="muted">Assign this ticket to add comments or files.</p>
          ) : null}
          <TicketThread
            comments={comments}
            userId={user?.id ?? ""}
            users={staffUsers ?? []}
            busy={commentBusy}
            error={commentError}
            locked={Boolean(ticket.deleted_at) || Boolean(user && !canWorkTicket(ticket, user))}
            onSend={onSend}
          />
          <TicketAttachments
            items={attachments}
            busy={attachBusy}
            error={attachError}
            locked={Boolean(ticket.deleted_at) || Boolean(user && !canWorkTicket(ticket, user))}
            onUpload={onUpload}
            loadFile={loadFile}
          />
          <TicketAudit
            logs={logs}
            userId={user?.id ?? ""}
            users={staffUsers ?? []}
            error={logError}
          />
        </>
      ) : null}
    </main>
  );
}
