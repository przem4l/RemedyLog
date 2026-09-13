import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { useConfirmAction } from "../components/useConfirmAction";
import { routingAssignees } from "../settings/routing";
import { vipClients, vipLine } from "../settings/vip";
import type { User, VIPRouting } from "../types/api";

export function SettingsVipPage() {
  const { client } = useAuth();
  const [routes, setRoutes] = useState<VIPRouting[] | null>(null);
  const [users, setUsers] = useState<User[]>([]);
  const [clientId, setClientId] = useState("");
  const [technicianId, setTechnicianId] = useState("");
  const [error, setError] = useState("");
  const [flash, setFlash] = useState("");
  const [busy, setBusy] = useState(false);
  const { request, dialog } = useConfirmAction(busy);
  const clients = useMemo(() => vipClients(users), [users]);
  const technicians = useMemo(() => routingAssignees(users), [users]);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setFlash("");
      setRoutes(null);
      try {
        const [nextRoutes, nextUsers] = await Promise.all([
          client.vipRoutings(),
          client.listUsers(),
        ]);
        if (cancelled) {
          return;
        }
        setRoutes(nextRoutes);
        setUsers(nextUsers);
        const nextClients = vipClients(nextUsers);
        const nextTechs = routingAssignees(nextUsers);
        setClientId((current) => current || nextClients[0]?.id || "");
        setTechnicianId((current) => current || nextTechs[0]?.id || "");
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Couldn't load VIP routes.");
          setRoutes([]);
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

  async function create() {
    if (!clientId || !technicianId || busy) {
      return;
    }
    setBusy(true);
    setError("");
    setFlash("");
    try {
      const next = await client.createVipRouting(clientId, technicianId);
      setRoutes((prev) => [next, ...(prev ?? [])]);
      setFlash("VIP route created.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't create VIP route.");
    } finally {
      setBusy(false);
    }
  }

  async function remove(id: string) {
    if (busy) {
      return;
    }
    setBusy(true);
    setError("");
    setFlash("");
    try {
      await client.deleteVipRouting(id);
      setRoutes((prev) => (prev ?? []).filter((item) => item.id !== id));
      setFlash("VIP route deleted.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't delete VIP route.");
    } finally {
      setBusy(false);
    }
  }

  function onSubmit(event: FormEvent) {
    event.preventDefault();
    request("create_vip", () => void create());
  }

  return (
    <main className="page page-app">
      <h1 className="brand">VIP</h1>
      <p className="muted">VIP assignment beats a category routing rule.</p>
      {error ? <p className="error">{error}</p> : null}
      {flash ? <p className="muted">{flash}</p> : null}
      {routes === null && !error ? <p className="muted">Loading…</p> : null}
      {routes && routes.length === 0 && !error ? (
        <p className="muted">No VIP routes yet.</p>
      ) : null}
      {routes && routes.length > 0 ? (
        <ul className="ticket-list">
          {routes.map((route) => (
            <li key={route.id}>
              <div className="handover-row">
                <p className="ticket-title">{vipLine(route, users)}</p>
                <div className="handover-actions">
                  <button
                    className="pill pill-inline"
                    type="button"
                    disabled={busy}
                    onClick={() => request("delete_vip", () => void remove(route.id))}
                  >
                    Delete
                  </button>
                </div>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      <form onSubmit={onSubmit}>
        <label className="field">
          <span>Client</span>
          <select value={clientId} onChange={(event) => setClientId(event.target.value)} required>
            {clients.map((user) => (
              <option key={user.id} value={user.id}>
                {user.email}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span>Technician</span>
          <select
            value={technicianId}
            onChange={(event) => setTechnicianId(event.target.value)}
            required
          >
            {technicians.map((user) => (
              <option key={user.id} value={user.id}>
                {user.email}
              </option>
            ))}
          </select>
        </label>
        <button className="pill" type="submit" disabled={busy || !clientId || !technicianId}>
          Create
        </button>
      </form>
      <p className="meta">
        <Link className="link" to="/settings">
          Back to settings
        </Link>
      </p>
      {dialog}
    </main>
  );
}
