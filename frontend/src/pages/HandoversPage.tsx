import { useEffect, useMemo, useRef, useState } from "react";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { ForceAssignForm } from "../components/ForceAssignForm";
import { HandoverForm } from "../components/HandoverForm";
import { HandoverRow } from "../components/HandoverRow";
import { Select } from "../components/Select";
import { focusFirstField } from "../components/focus";
import { useConfirmAction } from "../components/useConfirmAction";
import { can } from "../rbac";
import {
  defaultHandoverTicketId,
  forceAssignTargets,
  handoverAssignedTickets,
  handoverTargets,
  reloadHandoversAfterConflict,
  requestHandoverFromList,
} from "../tickets/handover";
import { loadSection } from "../tickets/sections";
import type { Handover, HandoverAdminAction, HandoverResponse, Ticket, User } from "../types/api";

export function HandoversPage() {
  const { client, user } = useAuth();
  const senior = can(user?.role ?? "client", "senior");
  const [mine, setMine] = useState<Handover[] | null>(null);
  const [all, setAll] = useState<Handover[] | null>(null);
  const [staffUsers, setStaffUsers] = useState<User[] | null>(null);
  const [error, setError] = useState("");
  const [allError, setAllError] = useState("");
  const [reassignError, setReassignError] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);
  const [reassignId, setReassignId] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [createBusy, setCreateBusy] = useState(false);
  const [createError, setCreateError] = useState("");
  const [createTickets, setCreateTickets] = useState<Ticket[] | null>(null);
  const [ticketId, setTicketId] = useState("");
  const [flash, setFlash] = useState("");
  const { request, dialog } = useConfirmAction(Boolean(busyId) || createBusy);
  const createRef = useRef<HTMLElement>(null);
  const createTitleRef = useRef<HTMLHeadingElement>(null);
  const openRef = useRef<HTMLButtonElement>(null);
  const wasOpen = useRef(false);

  const pendingTicketIds = useMemo(() => {
    const ids = new Set<string>();
    for (const item of mine ?? []) {
      ids.add(item.ticket_id);
    }
    for (const item of all ?? []) {
      ids.add(item.ticket_id);
    }
    return ids;
  }, [mine, all]);

  const assigned = useMemo(
    () => handoverAssignedTickets(createTickets ?? [], user?.id ?? ""),
    [createTickets, user?.id],
  );

  // "New handover" unmounts on click: move focus into the panel, then to its
  // first field once tickets and technicians have loaded.
  useEffect(() => {
    const panel = createRef.current;
    if (!createOpen || !panel) {
      return;
    }
    const active = document.activeElement;
    if (active === null || active === document.body || active === createTitleRef.current) {
      focusFirstField(panel, createTitleRef.current);
    }
  }, [createOpen, createBusy, createTickets, staffUsers]);

  // Closing the panel (cancel or sent) remounts "New handover"; return focus to it.
  useEffect(() => {
    if (!createOpen && wasOpen.current) {
      openRef.current?.focus();
    }
    wasOpen.current = createOpen;
  }, [createOpen]);

  const selectedPending = Boolean(ticketId) && pendingTicketIds.has(ticketId);
  const pendingHint = selectedPending
    ? "This ticket already has a pending handover. Accept, reject, or cancel it first."
    : "";

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setAllError("");
      setReassignId(null);
      setReassignError("");
      // Pending, users and all-pending are independent: load them in
      // parallel and apply each one as soon as it arrives.
      await Promise.all([
        loadSection(() => client.listPendingHandovers(), "Something went wrong.").then((result) => {
          if (cancelled) {
            return;
          }
          if (result.ok) {
            setMine(result.value);
          } else {
            setError(result.error);
            setMine([]);
          }
        }),
        loadSection(() => client.listUsers(), "").then((result) => {
          if (cancelled) {
            return;
          }
          if (result.ok) {
            setStaffUsers(result.value);
          } else {
            setStaffUsers((prev) => prev ?? []);
          }
        }),
        senior
          ? loadSection(() => client.listAllHandovers(), "Couldn't load all pending.").then(
              (result) => {
                if (cancelled) {
                  return;
                }
                if (result.ok) {
                  setAll(result.value);
                } else {
                  setAllError(result.error);
                  setAll([]);
                }
              },
            )
          : null,
      ]);
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client, senior]);

  function drop(id: string) {
    setMine((prev) => (prev ?? []).filter((item) => item.id !== id));
    setAll((prev) => (prev ?? []).filter((item) => item.id !== id));
    if (reassignId === id) {
      setReassignId(null);
      setReassignError("");
    }
  }

  // Applies fresh lists after a 409 and reports whether handover id is still
  // pending in them.
  async function refreshAfterConflict(err: unknown, id: string): Promise<boolean> {
    const fresh = await reloadHandoversAfterConflict(
      err,
      client.listPendingHandovers,
      senior ? client.listAllHandovers : undefined,
    );
    if (!fresh) {
      return true;
    }
    setMine(fresh.mine);
    if (fresh.all !== undefined) {
      setAll(fresh.all);
    }
    return [...fresh.mine, ...(fresh.all ?? [])].some((item) => item.id === id);
  }

  async function loadStaffUsers() {
    if (staffUsers !== null) {
      return;
    }
    try {
      setStaffUsers(await client.listUsers());
    } catch (err) {
      setReassignError(err instanceof ApiError ? err.message : "Couldn't load users.");
      setStaffUsers([]);
    }
  }

  async function openReassign(id: string) {
    setAllError("");
    setReassignError("");
    setReassignId(id);
    await loadStaffUsers();
  }

  async function onRespond(id: string, status: HandoverResponse) {
    if (busyId) {
      return;
    }
    setBusyId(id);
    setError("");
    try {
      await client.respondHandover(id, status);
      drop(id);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
      await refreshAfterConflict(err, id);
    } finally {
      setBusyId(null);
    }
  }

  async function onAdmin(id: string, action: Exclude<HandoverAdminAction, "reassign">) {
    if (busyId) {
      return;
    }
    setBusyId(id);
    setAllError("");
    try {
      await client.resolveHandover(id, action);
      drop(id);
    } catch (err) {
      setAllError(err instanceof ApiError ? err.message : "Something went wrong.");
      await refreshAfterConflict(err, id);
    } finally {
      setBusyId(null);
    }
  }

  async function onReassign(id: string, targetUserId: string) {
    if (busyId) {
      return;
    }
    setBusyId(id);
    setReassignError("");
    try {
      await client.resolveHandover(id, "reassign", targetUserId);
      drop(id);
    } catch (err) {
      const message = err instanceof ApiError ? err.message : "Something went wrong.";
      if (await refreshAfterConflict(err, id)) {
        setReassignError(message);
      } else {
        // The row is gone, and the reassign form with it: show the reason
        // above the list instead.
        setReassignId(null);
        setReassignError("");
        setAllError(message);
      }
    } finally {
      setBusyId(null);
    }
  }

  async function openCreate() {
    if (!user || createBusy) {
      return;
    }
    setCreateOpen(true);
    setCreateError("");
    setFlash("");
    setCreateTickets(null);
    setTicketId("");
    setCreateBusy(true);
    try {
      const [tickets, users] = await Promise.all([
        client.listTickets(100, 0, "", { assigned: "me", status: "Open" }),
        staffUsers !== null ? Promise.resolve(staffUsers) : client.listUsers(),
      ]);
      setStaffUsers(users);
      setCreateTickets(tickets);
      setTicketId(defaultHandoverTicketId(tickets, user.id, pendingTicketIds));
    } catch (err) {
      setCreateError(err instanceof ApiError ? err.message : "Couldn't load tickets.");
      setCreateTickets([]);
      setStaffUsers((prev) => prev ?? []);
    } finally {
      setCreateBusy(false);
    }
  }

  async function onCreate(toUser: string, reason: string) {
    if (createBusy) {
      return;
    }
    setCreateBusy(true);
    setCreateError("");
    try {
      const result = await requestHandoverFromList({
        ticketId,
        toUser,
        reason,
        pendingTicketIds,
        createHandover: client.createHandover,
        listPending: client.listPendingHandovers,
        listAll: senior ? client.listAllHandovers : undefined,
      });
      if (!result.created) {
        return;
      }
      setMine(result.mine);
      if (result.all !== undefined) {
        setAll(result.all);
      }
      setCreateOpen(false);
      setFlash("Handover requested.");
    } catch (err) {
      setCreateError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setCreateBusy(false);
    }
  }

  return (
    <main className="page page-app">
      <div className="page-col">
        <h1 className="queue-title">Handovers</h1>
        {flash ? (
          <p className="muted" role="status">
            {flash}
          </p>
        ) : null}
        {!createOpen ? (
          <button
            ref={openRef}
            className="pill ticket-create-submit handover-new"
            type="button"
            disabled={createBusy}
            onClick={() => void openCreate()}
          >
            New handover
          </button>
        ) : (
          <section className="handover-create" ref={createRef}>
            <h2 className="ticket-section" ref={createTitleRef} tabIndex={-1}>
              New handover
            </h2>
            {createTickets === null ? (
              <p className="muted" role="status">
                Loading…
              </p>
            ) : null}
            {createTickets && assigned.length === 0 && !createError ? (
              <div className="handover-empty">
                <p className="muted">No open tickets assigned to you.</p>
                <button
                  className="pill pill-inline"
                  type="button"
                  disabled={createBusy}
                  onClick={() => {
                    setCreateOpen(false);
                    setCreateError("");
                  }}
                >
                  Cancel
                </button>
              </div>
            ) : null}
            {createTickets && assigned.length > 0 ? (
              <div className="ticket-panel">
                <label className="field">
                  <span>Ticket</span>
                  <Select
                    label="Ticket"
                    value={ticketId}
                    onChange={setTicketId}
                    disabled={createBusy}
                    options={assigned.map((ticket) => ({
                      value: ticket.id,
                      label: pendingTicketIds.has(ticket.id)
                        ? `${ticket.title} (pending)`
                        : ticket.title,
                    }))}
                  />
                </label>
                {staffUsers === null ? (
                  <p className="muted" role="status">
                    Loading…
                  </p>
                ) : (
                  <HandoverForm
                    users={handoverTargets(staffUsers, user?.id ?? "")}
                    busy={createBusy}
                    error={createError || pendingHint}
                    onSubmit={onCreate}
                    onCancel={() => {
                      setCreateOpen(false);
                      setCreateError("");
                    }}
                  />
                )}
              </div>
            ) : null}
            {createError && assigned.length === 0 ? (
              <p className="error" role="alert">
                {createError}
              </p>
            ) : null}
          </section>
        )}
        <section>
          <h2 className="ticket-section">For me</h2>
          {error ? (
            <p className="error" role="alert">
              {error}
            </p>
          ) : null}
          {mine === null ? (
            <p className="muted" role="status">
              Loading…
            </p>
          ) : null}
          {mine && mine.length === 0 && !error ? (
            <p className="section-empty muted">Nobody has handed a ticket to you yet.</p>
          ) : null}
          {mine && mine.length > 0 ? (
            <ul className="ticket-list">
              {mine.map((handover) => (
                <li key={handover.id}>
                  <HandoverRow
                    handover={handover}
                    users={staffUsers ?? []}
                    selfId={user?.id ?? ""}
                    busy={busyId === handover.id}
                    actions={[
                      {
                        label: "Accept",
                        onClick: () =>
                          request("accept_handover", () => void onRespond(handover.id, "Accepted")),
                      },
                      {
                        label: "Reject",
                        onClick: () =>
                          request("reject_handover", () => void onRespond(handover.id, "Rejected")),
                      },
                    ]}
                  />
                </li>
              ))}
            </ul>
          ) : null}
        </section>
        {senior ? (
          <section className="handover-section">
            <h2 className="ticket-section">All pending</h2>
            {allError ? (
              <p className="error" role="alert">
                {allError}
              </p>
            ) : null}
            {all === null ? (
              <p className="muted" role="status">
                Loading…
              </p>
            ) : null}
            {all && all.length === 0 && !allError ? (
              <p className="section-empty muted">No pending handovers.</p>
            ) : null}
            {all && all.length > 0 ? (
              <ul className="ticket-list">
                {all.map((handover) => (
                  <li key={handover.id}>
                    <HandoverRow
                      handover={handover}
                      users={staffUsers ?? []}
                      selfId={user?.id ?? ""}
                      busy={busyId === handover.id}
                      actions={[
                        {
                          label: "Accept",
                          onClick: () =>
                            request("accept_handover", () => void onAdmin(handover.id, "accept")),
                        },
                        {
                          label: "Cancel",
                          onClick: () =>
                            request("cancel_handover", () => void onAdmin(handover.id, "cancel")),
                        },
                        {
                          label: "Reassign",
                          onClick: () =>
                            request("reassign_handover", () => void openReassign(handover.id)),
                        },
                      ]}
                    />
                    {reassignId === handover.id ? (
                      staffUsers === null ? (
                        <p className="muted" role="status">
                          Loading…
                        </p>
                      ) : (
                        <div className="ticket-panel">
                          <ForceAssignForm
                            users={forceAssignTargets(staffUsers, handover.from_user)}
                            busy={busyId === handover.id}
                            error={reassignError}
                            submitLabel="Reassign"
                            onSubmit={(targetUserId) => onReassign(handover.id, targetUserId)}
                            onCancel={() => {
                              setReassignId(null);
                              setReassignError("");
                            }}
                          />
                        </div>
                      )
                    ) : null}
                  </li>
                ))}
              </ul>
            ) : null}
          </section>
        ) : null}
        {dialog}
      </div>
    </main>
  );
}
