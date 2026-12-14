import { useEffect, useId, useState, type FormEvent } from "react";
import { Link, Navigate, useLocation, useNavigate } from "react-router";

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
import { takeResetToken } from "../auth/resetToken";

export function ResetPasswordPage() {
  const { user, ready, resetPassword } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  // Read once; the effect below then removes the token from the URL.
  const [token] = useState(() => takeResetToken(location.search).token);
  const [newPassword, setNewPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const policy = usePasswordPolicy();
  const errorId = useId();
  const rulesId = useId();

  // Strip the token only once the form will show. A signed-in user is sent
  // to "/" below, which already drops it; navigating here as well would run
  // after <Navigate> and put them back on a blank /reset-password.
  useEffect(() => {
    if (!ready || user) {
      return;
    }
    const split = takeResetToken(location.search);
    if (split.hadToken) {
      navigate(
        { pathname: location.pathname, search: split.search, hash: location.hash },
        { replace: true },
      );
    }
  }, [ready, user, location.pathname, location.search, location.hash, navigate]);

  if (!ready) {
    return null;
  }
  if (user) {
    return <Navigate to="/" replace />;
  }

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setError("");
    if (!token) {
      setError("This reset link is invalid or has expired.");
      return;
    }
    if (!isPasswordValid(newPassword, policy)) {
      setError(passwordRequirementsMessage);
      return;
    }
    setBusy(true);
    try {
      await resetPassword(token, newPassword);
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
        <h1 className="auth-title">Set new password</h1>
        <form onSubmit={(event) => void onSubmit(event)}>
          {error ? (
            <p className="error" role="alert" id={errorId}>
              {error}
            </p>
          ) : null}
          {!token ? (
            <p className="error" role="alert">
              This reset link is missing a token.
            </p>
          ) : null}
          <label className="field">
            <span>New password</span>
            <input
              type="password"
              autoComplete="new-password"
              {...fieldErrorProps(errorId, error === passwordRequirementsMessage, rulesId)}
              value={newPassword}
              onChange={(event) => setNewPassword(event.target.value)}
              required
              disabled={!token}
            />
          </label>
          <PasswordRequirements id={rulesId} password={newPassword} />
          <button className="pill" type="submit" disabled={busy || !token}>
            Save password
          </button>
        </form>
        <p className="muted auth-foot">
          <Link className="link" to="/forgot-password">
            Request a new link
          </Link>
        </p>
      </div>
    </main>
  );
}
