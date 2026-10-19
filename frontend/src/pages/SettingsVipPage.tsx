import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { useConfirmAction } from "../components/useConfirmAction";
import { formatRole } from "../rbac";
import { routingAssigneeLabel, routingAssignees } from "../settings/routing";
import { userRoles, type UserRoleFilter } from "../settings/users";
import { filterVipRoutings, vipClients } from "../settings/vip";
import type { User, VIPRouting } from "../types/api";

export function SettingsVipPage() {
  const { client } = useAuth();
  const [routes, setRoutes] = useState<VIPRouting[] | null>(null);
  const [users, setUsers] = useState<User[]>([]);
  const [clientId, setClientId] = useState("");
  const [technicianId, setTechnicianId] = useState("");
  const [listError, setListError] = useState("");
  const [error, setError] = useState("");
  const [flash, setFlash] = useState("");
  const [busy, setBusy] = useState(false);
  const [searchClient, setSearchClient] = useState("");
  const [searchTechnician, setSearchTechnician] = useState("");
  const [roleFilter, setRoleFilter] = useState<UserRoleFilter>("all");
  const { request, dialog } = useConfirmAction(busy);
  const clients = useMemo(() => vipClients(users), [users]);
  const technicians = useMemo(() => routingAssignees(users), [users]);
  const visible = routes
    ? filterVipRoutings(routes, users, searchClient, searchTechnician, roleFilter)
    : [];

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setListError("");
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
          setListError(err instanceof ApiError ? err.message : "Couldn't load VIP routes.");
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
      <h1 className="queue-title">VIP</h1>
      <p className="muted">VIP assignment beats a category routing rule.</p>
      {error ? <p className="error">{error}</p> : null}
      {flash ? <p className="muted">{flash}</p> : null}
      <section>
        {routes === null && !listError ? <p className="muted">Loading…</p> : null}
        {listError ? <p className="error">{listError}</p> : null}
        {routes && routes.length === 0 && !listError ? (
          <p className="queue-empty muted">No VIP routes yet.</p>
        ) : null}
        {routes && routes.length > 0 ? (
          <details className="fold settings-fold" open>
            <summary>VIP list · Total: {routes.length}</summary>
            <div className="fold-body">
              <div className="chip-row" aria-label="Role">
                <button
                  type="button"
                  aria-pressed={roleFilter === "all"}
                  className={roleFilter === "all" ? "chip active" : "chip"}
                  onClick={() => setRoleFilter("all")}
                >
                  All
                </button>
                {userRoles.map((name) => (
                  <button
                    key={name}
                    type="button"
                    aria-pressed={roleFilter === name}
                    className={roleFilter === name ? "chip active" : "chip"}
                    onClick={() => setRoleFilter(name)}
                  >
                    {formatRole(name)}
                  </button>
                ))}
              </div>
              <div className="user-filters">
                <label className="field">
                  <span>Search by client e-mail:</span>
                  <input
                    type="search"
                    value={searchClient}
                    onChange={(event) => setSearchClient(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
                <label className="field">
                  <span>Search by technician e-mail:</span>
                  <input
                    type="search"
                    value={searchTechnician}
                    onChange={(event) => setSearchTechnician(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
              </div>
              {visible.length === 0 ? (
                <p className="queue-empty muted">No VIP routes match these filters.</p>
              ) : (
                <ul className="ticket-list">
                  {visible.map((route) => (
                    <li key={route.id}>
                      <div className="ticket-row">
                        <span className="ticket-copy">
                          <span className="ticket-title">
                            {routingAssigneeLabel(users, route.client_id)}
                          </span>
                          <span className="ticket-meta">
                            {routingAssigneeLabel(users, route.technician_id)}
                          </span>
                        </span>
                        <button
                          className="pill pill-inline"
                          type="button"
                          disabled={busy}
                          onClick={() => request("delete_vip", () => void remove(route.id))}
                        >
                          Delete
                        </button>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </details>
        ) : null}
      </section>
      <section className="user-create">
        <h2 className="ticket-section">Create route</h2>
        <form className="handover-form ticket-panel" onSubmit={onSubmit}>
          <label className="field">
            <span>Client</span>
            <Select
              value={clientId}
              onChange={setClientId}
              options={clients.map((user) => ({ value: user.id, label: user.email }))}
            />
          </label>
          <label className="field">
            <span>Technician</span>
            <Select
              value={technicianId}
              onChange={setTechnicianId}
              options={technicians.map((user) => ({ value: user.id, label: user.email }))}
            />
          </label>
          <button
            className="pill ticket-create-submit"
            type="submit"
            disabled={busy || !clientId || !technicianId}
          >
            Create
          </button>
        </form>
      </section>
      <p className="meta">
        <Link className="link" to="/settings">
          Back to settings
        </Link>
      </p>
      {dialog}
    </main>
  );
}
