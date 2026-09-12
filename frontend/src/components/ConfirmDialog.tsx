export function ConfirmDialog({
  title,
  busy,
  onConfirm,
  onCancel,
}: {
  title: string;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <div
      className="confirm-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="confirm-title"
      onClick={onCancel}
    >
      <div className="confirm-box" onClick={(event) => event.stopPropagation()}>
        <p id="confirm-title">{title}</p>
        <div className="confirm-actions">
          <button className="pill pill-inline" type="button" disabled={busy} onClick={onConfirm}>
            Confirm
          </button>
          <button className="pill pill-inline" type="button" disabled={busy} onClick={onCancel}>
            Cancel
          </button>
        </div>
      </div>
    </div>
  );
}
