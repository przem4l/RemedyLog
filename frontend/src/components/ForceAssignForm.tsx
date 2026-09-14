import { useState, type FormEvent } from "react";

import { Select } from "./Select";
import type { User } from "../types/api";

export function ForceAssignForm({
  users,
  busy,
  error,
  submitLabel = "Assign",
  onSubmit,
  onCancel,
}: {
  users: User[];
  busy: boolean;
  error: string;
  submitLabel?: string;
  onSubmit: (assignedTo: string) => Promise<void>;
  onCancel: () => void;
}) {
  const [assignedTo, setAssignedTo] = useState(users[0]?.id ?? "");

  async function onSend(event: FormEvent) {
    event.preventDefault();
    if (!assignedTo || busy) {
      return;
    }
    await onSubmit(assignedTo);
  }

  return (
    <form className="handover-form" onSubmit={(event) => void onSend(event)}>
      {error ? <p className="error">{error}</p> : null}
      {users.length === 0 ? <p className="muted">No technicians available.</p> : null}
      {users.length > 0 ? (
        <label className="field">
          <span>Assignee</span>
          <Select
            value={assignedTo}
            onChange={setAssignedTo}
            options={users.map((user) => ({ value: user.id, label: user.email }))}
          />
        </label>
      ) : null}
      <div className="handover-actions">
        <button className="pill pill-inline" type="submit" disabled={busy || !assignedTo}>
          {submitLabel}
        </button>
        <button className="pill pill-inline" type="button" disabled={busy} onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}
