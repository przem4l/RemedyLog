import { useId, useState, type FormEvent } from "react";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router";

import { fieldErrorProps } from "../a11y";
import { useAuth } from "../auth/AuthProvider";
import { BrandWordmark } from "../components/BrandWordmark";
import {
  isPasswordValid,
  passwordRequirementsMessage,
  passwordUpdateError,
  usePasswordPolicy,
} from "../auth/password";
import { PasswordRequirements } from "../components/PasswordRequirements";

export function ChangePasswordPage() {
  const { user, ready, updatePassword } = useAuth();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const [email, setEmail] = useState(params.get("email") ?? "");
  const [oldPassword, setOldPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const policy = usePasswordPolicy();
  const errorId = useId();
  const rulesId = useId();

  if (!ready) {
    return null;
  }
  if (user) {
    return <Navigate to="/" replace />;
  }

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setError("");
    if (!isPasswordValid(newPassword, policy)) {
      setError(passwordRequirementsMessage);
      return;
    }
    setBusy(true);
    try {
      await updatePassword(email, oldPassword, newPassword);
      navigate("/", { replace: true });
    } catch (err) {
      setError(passwordUpdateError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="page page-auth">
      <div className="auth-stack">
        <p className="auth-mark">
          <BrandWordmark />
        </p>
        <h1 className="auth-title">Update password</h1>
        <form onSubmit={(event) => void onSubmit(event)}>
          {error ? (
            <p className="error" role="alert" id={errorId}>
              {error}
            </p>
          ) : null}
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
              {...fieldErrorProps(errorId, error === passwordRequirementsMessage, rulesId)}
              value={newPassword}
              onChange={(event) => setNewPassword(event.target.value)}
              required
            />
          </label>
          <PasswordRequirements id={rulesId} password={newPassword} />
          <button className="pill" type="submit" disabled={busy}>
            Update
          </button>
        </form>
        <p className="muted auth-foot">
          <Link className="link" to="/login">
            Back to sign in
          </Link>
        </p>
      </div>
    </main>
  );
}
