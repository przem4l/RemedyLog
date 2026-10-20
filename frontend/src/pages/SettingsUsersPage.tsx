import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { isPasswordValid, passwordChecks } from "../auth/password";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { SettingsActions } from "../components/SettingsActions";
import { useConfirmAction } from "../components/useConfirmAction";
import { formatRole } from "../rbac";
import {
  filterUsers,
  insertUserByEmail,
  userAccountPath,
  userRoles,
  userTicketsPath,
  type UserRoleFilter,
} from "../settings/users";
import type { User } from "../types/api";
import { formatPerson } from "../users/display";

export function SettingsUsersPage() {
  const { client } = useAuth();
  const [users, setUsers] = useState<User[] | null>(null);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<(typeof userRoles)[number]>("client");
  const [listError, setListError] = useState("");
  const [error, setError] = useState("");
  const [flash, setFlash] = useState("");
  const [busy, setBusy] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [searchEmail, setSearchEmail] = useState("");
  const [searchId, setSearchId] = useState("");
  const [roleFilter, setRoleFilter] = useState<UserRoleFilter>("all");
  const { request, dialog } = useConfirmAction(busy);
  const checks = useMemo(() => passwordChecks(password), [password]);
  const visible = users ? filterUsers(users, searchEmail, searchId, roleFilter) : [];

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setListError("");
      setUsers(null);
      try {
        const next = await client.listUsers();
        if (cancelled) {
          return;
        }
        setUsers(next);
      } catch (err) {
        if (!cancelled) {
          setListError(err instanceof ApiError ? err.message : "Couldn't load users.");
          setUsers([]);
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

  function closeCreate() {
    setCreateOpen(false);
    setEmail("");
    setPassword("");
    setRole("client");
    setError("");
  }

  async function create() {
    if (busy) {
      return;
    }
    setBusy(true);
    setError("");
    setFlash("");
    try {
      const next = await client.createUser(email.trim(), password, role);
      setUsers((prev) => insertUserByEmail(prev ?? [], next));
      closeCreate();
      setFlash("User created — must change password at first login.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't create user.");
    } finally {
      setBusy(false);
    }
  }

  function onSubmit(event: FormEvent) {
    event.preventDefault();
    if (!isPasswordValid(password)) {
      setError("Password does not meet the requirements.");
      return;
    }
    request("create_user", () => void create());
  }

  async function saveRole(id: string, next: string) {
    if (busy) {
      return;
    }
    setBusy(true);
    setError("");
    setFlash("");
    try {
      const updated = await client.updateUserRole(id, next);
      setUsers((prev) => (prev ?? []).map((item) => (item.id === updated.id ? updated : item)));
      setFlash("Role updated.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't update role.");
    } finally {
      setBusy(false);
    }
  }

  function changeRole(target: User, next: string) {
    if (busy || next === target.role) {
      return;
    }
    request("update_role", () => void saveRole(target.id, next));
  }

  return (
    <main className="page page-app">
      <div className="page-head">
        <div>
          <h1 className="queue-title">Users</h1>
          {users ? <p className="muted">{users.length} accounts</p> : null}
        </div>
        {!createOpen ? (
          <button
            className="pill ticket-create-submit"
            type="button"
            onClick={() => {
              setError("");
              setFlash("");
              setCreateOpen(true);
            }}
          >
            Create account
          </button>
        ) : null}
      </div>
      {error ? <p className="error">{error}</p> : null}
      {flash ? <p className="muted">{flash}</p> : null}
      {createOpen ? (
        <section className="user-create">
          <h2 className="ticket-section">Create account</h2>
          <p className="muted">New users must change password at first login.</p>
          <form className="handover-form ticket-panel" onSubmit={onSubmit}>
            <label className="field">
              <span>Email</span>
              <input
                type="email"
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                required
              />
            </label>
            <label className="field">
              <span>Password</span>
              <input
                type="password"
                autoComplete="new-password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                required
              />
            </label>
            <ul className="checks">
              <li className={checks.minLength ? "ok" : undefined}>At least 8 characters</li>
              <li className={checks.uppercase ? "ok" : undefined}>One uppercase letter</li>
              <li className={checks.number ? "ok" : undefined}>One number</li>
              <li className={checks.special ? "ok" : undefined}>One special character</li>
            </ul>
            <label className="field">
              <span>Role</span>
              <Select
                value={role}
                onChange={(next) => setRole(next as (typeof userRoles)[number])}
                options={userRoles.map((name) => ({ value: name, label: formatRole(name) }))}
              />
            </label>
            <div className="settings-actions">
              <button className="pill ticket-create-submit" type="submit" disabled={busy}>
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
        {users === null && !listError ? <p className="muted">Loading…</p> : null}
        {listError ? <p className="error">{listError}</p> : null}
        {users ? (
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
                  <span>Search by e-mail</span>
                  <input
                    type="search"
                    value={searchEmail}
                    onChange={(event) => setSearchEmail(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
                <label className="field">
                  <span>Search by ID</span>
                  <input
                    type="search"
                    value={searchId}
                    onChange={(event) => setSearchId(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
              </div>
            </div>
            {users.length === 0 && !listError ? (
              <p className="section-empty muted">No users yet.</p>
            ) : null}
            {users.length > 0 && visible.length === 0 ? (
              <p className="section-empty muted">No accounts match these filters.</p>
            ) : null}
            {visible.length > 0 ? (
              <ul className="ticket-list">
                {visible.map((user) => (
                  <li key={user.id}>
                    <div className="ticket-row">
                      <span className="ticket-copy">
                        <span className="ticket-title">{user.email}</span>
                        <span className="ticket-meta">
                          {formatPerson(user.id, users)}
                          {" · "}
                          <Link className="link" to={userAccountPath(user.id)}>
                            Account
                          </Link>
                          {" · "}
                          <Link className="link" to={userTicketsPath(user.role, user.id)}>
                            Tickets
                          </Link>
                        </span>
                      </span>
                      <label className="user-role">
                        <span>Role</span>
                        <Select
                          value={user.role}
                          disabled={busy}
                          onChange={(next) => changeRole(user, next)}
                          options={userRoles.map((name) => ({
                            value: name,
                            label: formatRole(name),
                          }))}
                        />
                      </label>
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
