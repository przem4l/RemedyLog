import { useEffect, useState } from "react";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { HandoverRow } from "../components/HandoverRow";
import type { Handover, HandoverResponse } from "../types/api";

export function HandoversPage() {
  const { client } = useAuth();
  const [items, setItems] = useState<Handover[] | null>(null);
  const [error, setError] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      try {
        const next = await client.listPendingHandovers();
        if (!cancelled) {
          setItems(next);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Something went wrong.");
          setItems([]);
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

  async function onRespond(id: string, status: HandoverResponse) {
    if (busyId) {
      return;
    }
    setBusyId(id);
    setError("");
    try {
      await client.respondHandover(id, status);
      setItems((prev) => (prev ?? []).filter((item) => item.id !== id));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusyId(null);
    }
  }

  return (
    <main className="page page-app">
      <h1 className="brand">Handovers</h1>
      <p className="muted">For me</p>
      {error ? <p className="error">{error}</p> : null}
      {items === null ? <p className="muted">Loading…</p> : null}
      {items && items.length === 0 && !error ? (
        <p className="muted">No handovers waiting for you.</p>
      ) : null}
      {items && items.length > 0 ? (
        <ul className="ticket-list">
          {items.map((handover) => (
            <li key={handover.id}>
              <HandoverRow
                handover={handover}
                busy={busyId === handover.id}
                onRespond={(status) => void onRespond(handover.id, status)}
              />
            </li>
          ))}
        </ul>
      ) : null}
    </main>
  );
}
