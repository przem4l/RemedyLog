import { useId, useState, type FormEvent } from "react";

import { Select } from "./Select";
import { fieldErrorProps } from "../a11y";
import { textLimitError, textLimits } from "../text";
import type { User } from "../types/api";
import { userPickerOptions } from "../users/display";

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
  const [toUser, setToUser] = useState("");
  const [reason, setReason] = useState("");
  const reasonError = textLimitError("Reason", reason, textLimits.handoverReason);
  const reasonErrorId = useId();

  async function onSend(event: FormEvent) {
    event.preventDefault();
    if (!toUser || busy || reasonError) {
      return;
    }
    await onSubmit(toUser, reason.trim());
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
          <span>To</span>
          <Select
            label="To"
            value={toUser}
            onChange={setToUser}
            options={userPickerOptions(users)}
          />
        </label>
      ) : null}
      <label className="field">
        <span>Reason</span>
        <input
          value={reason}
          onChange={(event) => setReason(event.target.value)}
          {...fieldErrorProps(reasonErrorId, Boolean(reasonError))}
        />
      </label>
      {reasonError ? (
        <p className="error" role="alert" id={reasonErrorId}>
          {reasonError}
        </p>
      ) : null}
      <div className="handover-actions">
        <button
          className="pill pill-inline"
          type="submit"
          disabled={busy || !toUser || Boolean(reasonError)}
        >
          Send
        </button>
        <button className="pill pill-inline" type="button" disabled={busy} onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}
