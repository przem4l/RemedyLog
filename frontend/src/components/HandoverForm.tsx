import { useState, type FormEvent } from "react";

import type { User } from "../types/api";

export function HandoverForm({
  users,
  busy,
  error,
  onSubmit,
  onCancel,
}: {
  users: User[];
  busy: boolean;
  error: string;
  onSubmit: (toUser: string, reason: string) => Promise<void>;
  onCancel: () => void;
}) {
  const [toUser, setToUser] = useState(users[0]?.id ?? "");
  const [reason, setReason] = useState("");

  async function onSend(event: FormEvent) {
    event.preventDefault();
    if (!toUser || busy) {
      return;
    }
    await onSubmit(toUser, reason.trim());
  }

  return (
    <form className="handover-form" onSubmit={(event) => void onSend(event)}>
      {error ? <p className="error">{error}</p> : null}
      {users.length === 0 ? <p className="muted">No technicians available.</p> : null}
      {users.length > 0 ? (
        <label className="field">
          <span>To</span>
          <select value={toUser} onChange={(event) => setToUser(event.target.value)} required>
            {users.map((user) => (
              <option key={user.id} value={user.id}>
                {user.email}
              </option>
            ))}
          </select>
        </label>
      ) : null}
      <label className="field">
        <span>Reason</span>
        <input value={reason} onChange={(event) => setReason(event.target.value)} maxLength={500} />
      </label>
      <div className="handover-actions">
        <button className="pill pill-inline" type="submit" disabled={busy || !toUser}>
          Send
        </button>
        <button className="pill pill-inline" type="button" disabled={busy} onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}
