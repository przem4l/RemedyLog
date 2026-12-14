import { useState, type FormEvent } from "react";

import { Select } from "./Select";
import type { User } from "../types/api";
import { userPickerOptions } from "../users/display";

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
  const [assignedTo, setAssignedTo] = useState("");

  async function onSend(event: FormEvent) {
    event.preventDefault();
    if (!assignedTo || busy) {
      return;
    }
    await onSubmit(assignedTo);
  }

  return (
    <form className="handover-form" onSubmit={(event) => void onSend(event)}>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
      {users.length === 0 ? <p className="muted">No technicians available.</p> : null}
      {users.length > 0 ? (
        <label className="field">
          <span>Assignee</span>
          <Select
            label="Assignee"
            value={assignedTo}
            onChange={setAssignedTo}
            options={userPickerOptions(users)}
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
