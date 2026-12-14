import { useEffect, useState, type FormEvent } from "react";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { NumberField } from "../components/NumberField";
import { SettingsActions } from "../components/SettingsActions";
import { useConfirmAction } from "../components/useConfirmAction";
import { can, formatRole } from "../rbac";
import { limitRoles, orderedRoleLimits, roleLimitChanges } from "../settings/limits";

export function SettingsLimitsPage() {
  const { client, user } = useAuth();
  const admin = can(user?.role ?? "client", "admin");
  const [values, setValues] = useState<Record<string, string> | null>(null);
  const [saved, setSaved] = useState(orderedRoleLimits([]));
  const [error, setError] = useState("");
  const [flash, setFlash] = useState("");
  const [busy, setBusy] = useState(false);
  const { request, dialog } = useConfirmAction(busy);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setFlash("");
      setValues(null);
      try {
        const next = orderedRoleLimits(await client.roleLimits());
        if (cancelled) {
          return;
        }
        setSaved(next);
        setValues(
          Object.fromEntries(next.map((item) => [item.role, item.limit ? String(item.limit) : ""])),
        );
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Couldn't load limits.");
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

  async function save() {
    if (!values || busy || !admin) {
      return;
    }
    const changes = roleLimitChanges(saved, values);
    if (changes.length === 0) {
      setError("No valid changes to save.");
      return;
    }
    setBusy(true);
    setError("");
    setFlash("");
    try {
      let latest = saved;
      for (const change of changes) {
        const updated = await client.updateRoleLimit(change.role, change.limit);
        latest = latest.map((item) =>
          item.role === updated.role_name
            ? { role: updated.role_name, limit: updated.max_concurrent_tickets }
            : item,
        );
      }
      setSaved(latest);
      setValues(
        Object.fromEntries(latest.map((item) => [item.role, item.limit ? String(item.limit) : ""])),
      );
      setFlash("Limits updated.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't update limits.");
    } finally {
      setBusy(false);
    }
  }

  function onSubmit(event: FormEvent) {
    event.preventDefault();
    request("update_limits", () => void save());
  }

  return (
    <main className="page page-app">
      <div className="page-col">
        <h1 className="queue-title">Limits</h1>
        <p className="muted">Max concurrent tickets per role. Only an admin can change them.</p>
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
        {values === null && !error ? (
          <p className="muted" role="status">
            Loading…
          </p>
        ) : null}
        {values ? (
          <form className="settings-form" onSubmit={onSubmit}>
            <div className="ticket-panel">
              {limitRoles.map((role) => (
                <label className="field" key={role}>
                  <span>{formatRole(role)}</span>
                  <NumberField
                    min={1}
                    step={1}
                    value={values[role] ?? ""}
                    onChange={(next) => setValues((prev) => ({ ...(prev ?? {}), [role]: next }))}
                    required
                    readOnly={!admin}
                  />
                </label>
              ))}
            </div>
            <SettingsActions>
              {admin ? (
                <button className="pill ticket-create-submit" type="submit" disabled={busy}>
                  Save
                </button>
              ) : null}
            </SettingsActions>
          </form>
        ) : (
          <SettingsActions />
        )}
        {dialog}
      </div>
    </main>
  );
}
