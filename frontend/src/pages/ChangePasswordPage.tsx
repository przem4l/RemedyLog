import { useMemo, useState, type FormEvent } from "react";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { isPasswordValid, passwordChecks } from "../auth/password";

export function ChangePasswordPage() {
  const { user, ready, updatePassword } = useAuth();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const [email, setEmail] = useState(params.get("email") ?? "");
  const [oldPassword, setOldPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const checks = useMemo(() => passwordChecks(newPassword), [newPassword]);

  if (!ready) {
    return null;
  }
  if (user) {
    return <Navigate to="/" replace />;
  }

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setError("");
    if (!isPasswordValid(newPassword)) {
      setError("New password does not meet the requirements.");
      return;
    }
    setBusy(true);
    try {
      await updatePassword(email, oldPassword, newPassword);
      navigate("/", { replace: true });
    } catch (err) {
      if (err instanceof ApiError && err.status === 429) {
        setError("Wait a moment, then try again.");
      } else if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError("Something went wrong.");
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="page">
      <h1 className="brand">RemedyLog</h1>
      <form onSubmit={(event) => void onSubmit(event)}>
        {error ? <p className="error">{error}</p> : null}
        <label className="field">
          <span>Email</span>
          <input
            type="email"
            autoComplete="username"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            required
          />
        </label>
        <label className="field">
          <span>Old password</span>
          <input
            type="password"
            autoComplete="current-password"
            value={oldPassword}
            onChange={(event) => setOldPassword(event.target.value)}
            required
          />
        </label>
        <label className="field">
          <span>New password</span>
          <input
            type="password"
            autoComplete="new-password"
            value={newPassword}
            onChange={(event) => setNewPassword(event.target.value)}
            required
          />
        </label>
        <ul className="checks">
          <li className={checks.minLength ? "ok" : undefined}>At least 8 characters</li>
          <li className={checks.uppercase ? "ok" : undefined}>One uppercase letter</li>
          <li className={checks.number ? "ok" : undefined}>One number</li>
          <li className={checks.special ? "ok" : undefined}>One special character</li>
        </ul>
        <button className="pill" type="submit" disabled={busy}>
          Update
        </button>
      </form>
      <p className="muted" style={{ marginTop: "1.5rem" }}>
        <Link className="link" to="/login">
          Back to sign in
        </Link>
      </p>
    </main>
  );
}
