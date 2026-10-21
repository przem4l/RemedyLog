import type { MetricCell } from "../tickets/metrics";
import { InfoTip } from "./InfoTip";

export function MetricStrip({ cells }: { cells: MetricCell[] }) {
  return (
    <div className="metric-strip">
      {cells.map((cell) => (
        <div className="metric-cell" key={cell.label}>
          {cell.hint ? <InfoTip label={cell.hint} /> : null}
          <p className="metric-label">{cell.label}</p>
          <p
            className={`metric-value${cell.tone && cell.tone !== "default" ? ` ${cell.tone}` : ""}`}
          >
            {cell.value}
          </p>
        </div>
      ))}
    </div>
  );
}
