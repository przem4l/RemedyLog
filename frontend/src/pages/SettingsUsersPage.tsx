import { useMemo, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { isPasswordValid, passwordChecks } from "../auth/password";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { useConfirmAction } from "../components/useConfirmAction";
import { formatRole } from "../rbac";
import { userRoles } from "../settings/users";
import type { User } from "../types/api";

export function SettingsUsersPage() {
  const { client } = useAuth();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<(typeof userRoles)[number]>("client");
  const [created, setCreated] = useState<User | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const { request, dialog } = useConfirmAction(busy);
  const checks = useMemo(() => passwordChecks(password), [password]);

  async function create() {
    if (busy) {
      return;
    }
    setBusy(true);
    setError("");
    setCreated(null);
    try {
      const next = await client.createUser(email.trim(), password, role);
      setCreated(next);
      setEmail("");
      setPassword("");
      setRole("client");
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
      <p className="muted">There is no user list in the API. Create one account at a time.</p>
      {error ? <p className="error">{error}</p> : null}
      {created ? (
        <>
          <p className="muted">User created — must change password at first login.</p>
          <p>{created.email}</p>
          <p className="meta">
            {formatRole(created.role)} · {created.id}
          </p>
        </>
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
