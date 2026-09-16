import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { isPasswordValid, passwordChecks } from "../auth/password";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { useConfirmAction } from "../components/useConfirmAction";
import { formatRole } from "../rbac";
import { insertUserByEmail, userRoles } from "../settings/users";
import { shortId } from "../tickets/format";
import type { User } from "../types/api";

export function SettingsUsersPage() {
  const { client } = useAuth();
  const [users, setUsers] = useState<User[] | null>(null);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<(typeof userRoles)[number]>("client");
  const [error, setError] = useState("");
  const [flash, setFlash] = useState("");
  const [busy, setBusy] = useState(false);
  const { request, dialog } = useConfirmAction(busy);
  const checks = useMemo(() => passwordChecks(password), [password]);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setFlash("");
      setUsers(null);
      try {
        const next = await client.listUsers();
        if (cancelled) {
          return;
        }
        setUsers(next);
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Couldn't load users.");
          setUsers([]);
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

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
      setEmail("");
      setPassword("");
      setRole("client");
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

  return (
    <main className="page page-app">
      <h1 className="brand">Users</h1>
      <p className="muted">Create an account. New users must change password at first login.</p>
      {error ? <p className="error">{error}</p> : null}
      {flash ? <p className="muted">{flash}</p> : null}
      {users === null && !error ? <p className="muted">Loading…</p> : null}
      {users && users.length === 0 && !error ? <p className="muted">No users yet.</p> : null}
      {users && users.length > 0 ? (
        <details className="fold" open>
          <summary>Account list · Total: {users.length}</summary>
          <ul className="ticket-list">
            {users.map((user) => (
              <li key={user.id}>
                <div className="ticket-row">
                  <span className="ticket-copy">
                    <span className="ticket-title">{user.email}</span>
                    <span className="ticket-meta">
                      {formatRole(user.role)} · {shortId(user.id)}
                    </span>
                  </span>
                </div>
              </li>
            ))}
          </ul>
        </details>
      ) : null}
      <form onSubmit={onSubmit}>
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
        <button className="pill" type="submit" disabled={busy}>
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
