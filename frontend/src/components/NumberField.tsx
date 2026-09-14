export function bumpNumber(
  value: string,
  delta: number,
  min?: number,
  max?: number,
  step = 1,
): string {
  const parsed = Number(value);
  const from = Number.isFinite(parsed) ? parsed : delta > 0 ? (min ?? 0) - step : (min ?? 0);
  let next = from + delta * step;
  if (min !== undefined) {
    next = Math.max(min, next);
  }
  if (max !== undefined) {
    next = Math.min(max, next);
  }
  if (!Number.isFinite(next)) {
    return value;
  }
  if (Number.isInteger(step)) {
    return String(Math.round(next));
  }
  return String(next);
}

export function NumberField({
  value,
  onChange,
  min,
  max,
  step = 1,
  required = false,
  readOnly = false,
}: {
  value: string;
  onChange: (value: string) => void;
  min?: number;
  max?: number;
  step?: number;
  required?: boolean;
  readOnly?: boolean;
}) {
  const parsed = Number(value);
  const atMin = min !== undefined && Number.isFinite(parsed) && parsed <= min;
  const atMax = max !== undefined && Number.isFinite(parsed) && parsed >= max;
  const empty = value === "";

  return (
    <div className="field-stepper">
      <input
        type="number"
        min={min}
        max={max}
        step={step}
        value={value}
        required={required}
        readOnly={readOnly}
        onChange={(event) => onChange(event.target.value)}
      />
      {readOnly ? null : (
        <div className="field-stepper-btns">
          <button
            className="field-stepper-btn up"
            type="button"
            aria-label="Increase"
            disabled={atMax}
            onClick={() => onChange(bumpNumber(value, 1, min, max, step))}
          />
          <button
            className="field-stepper-btn down"
            type="button"
            aria-label="Decrease"
            disabled={empty || atMin}
            onClick={() => onChange(bumpNumber(value, -1, min, max, step))}
          />
        </div>
      )}
    </div>
  );
}
