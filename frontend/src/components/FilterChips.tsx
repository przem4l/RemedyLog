import { queueFilters, type QueueFilter } from "../tickets/metrics";

export function FilterChips({
  value,
  onChange,
}: {
  value: QueueFilter;
  onChange: (next: QueueFilter) => void;
}) {
  return (
    <div className="chip-row" aria-label="Queue filters">
      {queueFilters.map((chip) => (
        <button
          key={chip.id}
          type="button"
          aria-pressed={value === chip.id}
          className={value === chip.id ? "chip active" : "chip"}
          onClick={() => onChange(chip.id)}
        >
          {chip.label}
        </button>
      ))}
    </div>
  );
}
