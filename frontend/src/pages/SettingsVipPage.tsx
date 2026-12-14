import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { SettingsActions } from "../components/SettingsActions";
import { focusFirstField } from "../components/focus";
import { useConfirmAction } from "../components/useConfirmAction";
import { formatRole } from "../rbac";
import { routingAssigneeLabel, routingAssignees } from "../settings/routing";
import { userRoles, type UserRoleFilter } from "../settings/users";
import { filterVipRoutings, vipClients } from "../settings/vip";
import type { User, VIPRouting } from "../types/api";
import { userPickerOptions } from "../users/display";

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
  const [createOpen, setCreateOpen] = useState(false);
  const [searchClient, setSearchClient] = useState("");
  const [searchTechnician, setSearchTechnician] = useState("");
  const [roleFilter, setRoleFilter] = useState<UserRoleFilter>("all");
  const { request, dialog } = useConfirmAction(busy);
  const formRef = useRef<HTMLFormElement>(null);
  const openRef = useRef<HTMLButtonElement>(null);
  const wasOpen = useRef(false);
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

  useEffect(() => {
    if (createOpen) {
      focusFirstField(formRef.current);
    } else if (wasOpen.current) {
      openRef.current?.focus();
    }
    wasOpen.current = createOpen;
  }, [createOpen]);

  function closeCreate() {
    setCreateOpen(false);
    setClientId("");
    setTechnicianId("");
    setError("");
  }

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
      closeCreate();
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
      <div className="page-head">
        <div>
          <h1 className="queue-title">VIP</h1>
          {routes ? <p className="muted">{routes.length} mappings</p> : null}
        </div>
        {!createOpen ? (
          <button
            ref={openRef}
            className="pill ticket-create-submit"
            type="button"
            onClick={() => {
              setError("");
              setFlash("");
              setCreateOpen(true);
            }}
          >
            Create route
          </button>
        ) : null}
      </div>
      <p className="muted">VIP assignment beats a category routing rule.</p>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
      {flash ? (
        <p className="muted" role="status">
          {flash}
        </p>
      ) : null}
      {createOpen ? (
        <section className="user-create">
          <h2 className="ticket-section">Create route</h2>
          <form ref={formRef} className="handover-form ticket-panel" onSubmit={onSubmit}>
            <label className="field">
              <span>Client</span>
              <Select
                label="Client"
                value={clientId}
                onChange={setClientId}
                options={userPickerOptions(clients)}
              />
            </label>
            <label className="field">
              <span>Technician</span>
              <Select
                label="Technician"
                value={technicianId}
                onChange={setTechnicianId}
                options={userPickerOptions(technicians)}
              />
            </label>
            <div className="settings-actions">
              <button
                className="pill ticket-create-submit"
                type="submit"
                disabled={busy || !clientId || !technicianId}
              >
                Create
              </button>
              <button
                className="pill pill-inline"
                type="button"
                disabled={busy}
                onClick={closeCreate}
              >
                Cancel
              </button>
            </div>
          </form>
        </section>
      ) : null}
      <section>
        {routes === null && !listError ? (
          <p className="muted" role="status">
            Loading…
          </p>
        ) : null}
        {listError ? (
          <p className="error" role="alert">
            {listError}
          </p>
        ) : null}
        {routes ? (
          <>
            <div className="users-toolbar">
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
                  <span>Search by client e-mail</span>
                  <input
                    type="search"
                    value={searchClient}
                    onChange={(event) => setSearchClient(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
                <label className="field">
                  <span>Search by technician e-mail</span>
                  <input
                    type="search"
                    value={searchTechnician}
                    onChange={(event) => setSearchTechnician(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
              </div>
            </div>
            {routes.length === 0 && !listError ? (
              <p className="section-empty muted">No VIP routes yet.</p>
            ) : null}
            {routes.length > 0 && visible.length === 0 ? (
              <p className="section-empty muted">No VIP routes match these filters.</p>
            ) : null}
            {visible.length > 0 ? (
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
            ) : null}
          </>
        ) : null}
      </section>
      <SettingsActions />
      {dialog}
    </main>
  );
}
