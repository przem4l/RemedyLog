import { useState, type FormEvent } from "react";
import { Link, Navigate, useNavigate } from "react-router";

import { ApiError, PasswordChangeRequiredError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { BrandWordmark } from "../components/BrandWordmark";

export function LoginPage() {
  const { user, ready, signIn } = useAuth();
  const navigate = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  if (!ready) {
    return null;
  }
  if (user) {
    return <Navigate to="/" replace />;
  }

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setError("");
    setBusy(true);
    try {
      await signIn(email, password);
      navigate("/", { replace: true });
    } catch (err) {
      if (err instanceof PasswordChangeRequiredError) {
        navigate(`/change-password?email=${encodeURIComponent(email)}`);
        return;
      }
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
    <main className="page page-auth">
      <div className="auth-stack">
        <p className="auth-mark">
          <BrandWordmark />
        </p>
        <h1 className="auth-title">Sign in</h1>
        <form onSubmit={(event) => void onSubmit(event)}>
          {error ? (
            <p className="error" role="alert">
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
            <span>Password</span>
            <input
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              required
            />
          </label>
          <button className="pill" type="submit" disabled={busy}>
            Sign in
          </button>
        </form>
        <p className="muted auth-foot">
          First login?{" "}
          <Link className="link" to="/change-password">
            Update password
          </Link>
        </p>
        <p className="muted auth-foot">
          <Link className="link" to="/forgot-password">
            Forgot password?
          </Link>
        </p>
      </div>
    </main>
  );
}
