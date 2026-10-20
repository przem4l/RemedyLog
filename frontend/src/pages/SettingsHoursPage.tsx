import { useEffect, useState, type FormEvent } from "react";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { SettingsActions } from "../components/SettingsActions";
import { useConfirmAction } from "../components/useConfirmAction";
import { hourChanges, hourFields, hourValues, type HourFieldKey } from "../settings/hours";

export function SettingsHoursPage() {
  const { client } = useAuth();
  const [values, setValues] = useState<Record<HourFieldKey, string> | null>(null);
  const [saved, setSaved] = useState(hourValues([]));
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
        const next = hourValues(await client.globalSettings());
        if (cancelled) {
          return;
        }
        setSaved(next);
        setValues(next);
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Couldn't load hours.");
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

  async function save() {
    if (!values || busy) {
      return;
    }
    const changes = hourChanges(saved, values);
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
        const updated = await client.updateSetting(change.key, change.value);
        latest = { ...latest, [updated.key]: updated.value };
      }
      setSaved(latest);
      setValues(latest);
      setFlash("Hours updated.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't update hours.");
    } finally {
      setBusy(false);
    }
  }

  function onSubmit(event: FormEvent) {
    event.preventDefault();
    request("update_hours", () => void save());
  }

  return (
    <main className="page page-app">
      <div className="page-col">
        <h1 className="queue-title">Hours</h1>
        <p className="muted">Days use 1=Mon through 7=Sun. Go validates the window.</p>
        {error ? <p className="error">{error}</p> : null}
        {flash ? <p className="muted">{flash}</p> : null}
        {values === null && !error ? <p className="muted">Loading…</p> : null}
        {values ? (
          <form className="settings-form" onSubmit={onSubmit}>
            <div className="ticket-panel">
              {hourFields.map((field) => (
                <label className="field" key={field.key}>
                  <span>{field.label}</span>
                  <input
                    value={values[field.key]}
                    onChange={(event) =>
                      setValues((prev) =>
                        prev ? { ...prev, [field.key]: event.target.value } : prev,
                      )
                    }
                    required
                  />
                </label>
              ))}
            </div>
            <SettingsActions>
              <button className="pill ticket-create-submit" type="submit" disabled={busy}>
                Save
              </button>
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
