import { useState, type FormEvent } from "react";
import { Link, Navigate } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { BrandWordmark } from "../components/BrandWordmark";

export function ForgotPasswordPage() {
  const { user, ready, client } = useAuth();
  const [email, setEmail] = useState("");
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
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
    setMessage("");
    setBusy(true);
    try {
      const result = await client.forgotPassword(email);
      setMessage(result.message);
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
    <main className="page page-auth">
      <div className="auth-stack">
        <p className="auth-mark">
          <BrandWordmark />
        </p>
        <h1 className="auth-title">Forgot password</h1>
        <form onSubmit={(event) => void onSubmit(event)}>
          {error ? (
            <p className="error" role="alert">
              {error}
            </p>
          ) : null}
          {message ? (
            <p className="muted" role="status">
              {message}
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
          <button className="pill" type="submit" disabled={busy}>
            Send reset link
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
