import { useId, useLayoutEffect, useRef, type KeyboardEvent } from "react";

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
  const dialog = useRef<HTMLDivElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const titleId = useId();

  useLayoutEffect(() => {
    const previous = document.activeElement;
    const target = cancel.current?.disabled ? dialog.current : cancel.current;
    target?.focus();
    return () => {
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, []);

  function onKey(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      if (!busy) onCancel();
    } else if (event.key === "Tab") {
      const buttons = dialog.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)");
      const first = buttons?.[0];
      const last = buttons?.[buttons.length - 1];
      if (!first) {
        event.preventDefault();
        dialog.current?.focus();
      } else if (
        event.shiftKey &&
        (document.activeElement === first || document.activeElement === dialog.current)
      ) {
        event.preventDefault();
        last?.focus();
      } else if (
        !event.shiftKey &&
        (document.activeElement === last || document.activeElement === dialog.current)
      ) {
        event.preventDefault();
        first.focus();
      }
    }
  }

  return (
    <div
      ref={dialog}
      tabIndex={-1}
      className="confirm-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby={titleId}
      onKeyDown={onKey}
      onClick={() => {
        if (!busy) onCancel();
      }}
    >
      <div className="confirm-box" onClick={(event) => event.stopPropagation()}>
        <p id={titleId}>{title}</p>
        <div className="confirm-actions">
          <button className="pill pill-inline" type="button" disabled={busy} onClick={onConfirm}>
            Confirm
          </button>
          <button
            ref={cancel}
            className="pill pill-inline"
            type="button"
            disabled={busy}
            onClick={onCancel}
          >
            Cancel
          </button>
        </div>
      </div>
    </div>
  );
}
