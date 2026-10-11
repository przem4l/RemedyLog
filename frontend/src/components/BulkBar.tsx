import type { ReactNode } from "react";

export function BulkBar({
  visibleCount,
  selectedCount,
  onToggleVisible,
  children,
}: {
  visibleCount: number;
  selectedCount: number;
  onToggleVisible: (checked: boolean) => void;
  children: ReactNode;
}) {
  const all = visibleCount > 0 && selectedCount === visibleCount;
  return (
    <div className="bulk-bar" role="toolbar" aria-label="Selected tickets">
      <label className="bulk-select">
        <input
          type="checkbox"
          checked={all}
          disabled={visibleCount === 0}
          onChange={(event) => onToggleVisible(event.target.checked)}
        />
        Select visible
      </label>
      <p className="muted">{selectedCount} selected</p>
      {children}
    </div>
  );
}
