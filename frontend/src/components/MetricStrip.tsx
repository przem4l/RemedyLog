import type { MetricCell } from "../tickets/metrics";

export function MetricStrip({ cells }: { cells: MetricCell[] }) {
  return (
    <div className="metric-strip">
      {cells.map((cell) => (
        <div className="metric-cell" key={cell.label}>
          <p className="metric-label">{cell.label}</p>
          <p
            className={`metric-value${cell.tone && cell.tone !== "default" ? ` ${cell.tone}` : ""}`}
          >
            {cell.value}
          </p>
          {cell.hint ? <p className="metric-hint">{cell.hint}</p> : null}
        </div>
      ))}
    </div>
  );
}
