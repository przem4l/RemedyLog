import { useEffect, useState, type FormEvent } from "react";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { NumberField } from "../components/NumberField";
import { SettingsActions } from "../components/SettingsActions";
import { useConfirmAction } from "../components/useConfirmAction";
import { orderedSlaHours, slaHourChanges, slaPriorities } from "../settings/sla";

export function SettingsSlaPage() {
  const { client } = useAuth();
  const [hours, setHours] = useState<Record<string, string> | null>(null);
  const [saved, setSaved] = useState(orderedSlaHours([]));
  const [error, setError] = useState("");
  const [flash, setFlash] = useState("");
  const [busy, setBusy] = useState(false);
  const { request, dialog } = useConfirmAction(busy);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setFlash("");
      setHours(null);
      try {
        const next = orderedSlaHours(await client.slaSettings());
        if (cancelled) {
          return;
        }
        setSaved(next);
        setHours(
          Object.fromEntries(
            next.map((item) => [item.priority, item.hours ? String(item.hours) : ""]),
          ),
        );
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Couldn't load SLA.");
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

  async function save() {
    if (!hours || busy) {
      return;
    }
    const changes = slaHourChanges(saved, hours);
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
        const updated = await client.updateSla(change.priority, change.hours);
        latest = latest.map((item) =>
          item.priority === updated.priority_level
            ? { priority: updated.priority_level, hours: updated.deadline_hours }
            : item,
        );
      }
      setSaved(latest);
      setHours(
        Object.fromEntries(
          latest.map((item) => [item.priority, item.hours ? String(item.hours) : ""]),
        ),
      );
      setFlash("SLA updated.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't update SLA.");
    } finally {
      setBusy(false);
    }
  }

  function onSubmit(event: FormEvent) {
    event.preventDefault();
    request("update_sla", () => void save());
  }

  return (
    <main className="page page-app">
      <div className="page-col">
        <h1 className="queue-title">SLA</h1>
        <p className="muted">Changing a deadline recalculates open unassigned tickets.</p>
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
        {hours === null && !error ? (
          <p className="muted" role="status">
            Loading…
          </p>
        ) : null}
        {hours ? (
          <form className="settings-form" onSubmit={onSubmit}>
            <div className="ticket-panel">
              {slaPriorities.map((priority) => (
                <label className="field" key={priority}>
                  <span>{priority} (business hours)</span>
                  <NumberField
                    min={1}
                    step={1}
                    value={hours[priority] ?? ""}
                    onChange={(next) => setHours((prev) => ({ ...(prev ?? {}), [priority]: next }))}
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
