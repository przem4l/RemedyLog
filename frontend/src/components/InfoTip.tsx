import { useId } from "react";

export function InfoTip({ label }: { label: string }) {
  const id = useId();

  return (
    <span className="info-tip">
      <button type="button" className="info-tip-btn" aria-label={label} aria-describedby={id}>
        <svg
          width="14"
          height="14"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.7"
          strokeLinecap="round"
          aria-hidden
        >
          <circle cx="12" cy="12" r="9" />
          <path d="M12 11v6" />
          <circle cx="12" cy="8" r="1.15" fill="currentColor" stroke="none" />
        </svg>
      </button>
      <span className="info-tip-bubble" id={id} role="tooltip">
        {label}
      </span>
    </span>
  );
}
