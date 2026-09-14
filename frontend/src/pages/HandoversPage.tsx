import { useEffect, useState } from "react";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { ForceAssignForm } from "../components/ForceAssignForm";
import { HandoverRow } from "../components/HandoverRow";
import { useConfirmAction } from "../components/useConfirmAction";
import { can } from "../rbac";
import { forceAssignTargets } from "../tickets/handover";
import type { Handover, HandoverAdminAction, HandoverResponse, User } from "../types/api";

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
  const { request, dialog } = useConfirmAction(Boolean(busyId));

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setAllError("");
      setReassignId(null);
      setReassignError("");
      try {
        const next = await client.listPendingHandovers();
        if (!cancelled) {
          setMine(next);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Something went wrong.");
          setMine([]);
        }
      }
      if (!senior) {
        return;
      }
      try {
        const next = await client.listAllHandovers();
        if (!cancelled) {
          setAll(next);
        }
      } catch (err) {
        if (!cancelled) {
          setAllError(err instanceof ApiError ? err.message : "Couldn't load all pending.");
          setAll([]);
        }
      }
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
      setReassignError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusyId(null);
    }
  }

  return (
    <main className="page page-app">
      <h1 className="brand">Handovers</h1>
      <section>
        <p className="muted">For me</p>
        {error ? <p className="error">{error}</p> : null}
        {mine === null ? <p className="muted">Loading…</p> : null}
        {mine && mine.length === 0 && !error ? (
          <p className="muted">Nobody has handed a ticket to you yet.</p>
        ) : null}
        {mine && mine.length > 0 ? (
          <ul className="ticket-list">
            {mine.map((handover) => (
              <li key={handover.id}>
                <HandoverRow
                  handover={handover}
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
          <p className="muted">All pending</p>
          {allError ? <p className="error">{allError}</p> : null}
          {all === null ? <p className="muted">Loading…</p> : null}
          {all && all.length === 0 && !allError ? (
            <p className="muted">
              No pending handovers. To create one, open a ticket assigned to you and choose
              Handover.
            </p>
          ) : null}
          {all && all.length > 0 ? (
            <ul className="ticket-list">
              {all.map((handover) => (
                <li key={handover.id}>
                  <HandoverRow
                    handover={handover}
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
                      <p className="muted">Loading…</p>
                    ) : (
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
                    )
                  ) : null}
                </li>
              ))}
            </ul>
          ) : null}
        </section>
      ) : null}
      {dialog}
    </main>
  );
}
