import { useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";

export type SelectOption = {
  value: string;
  label: string;
};

export function Select({
  value,
  onChange,
  options,
  disabled = false,
  label,
}: {
  value: string;
  onChange: (value: string) => void;
  options: SelectOption[];
  disabled?: boolean;
  /** Accessible label; the trigger is then named "{label} {current value}". */
  label?: string;
}) {
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const menuId = useId();
  const triggerId = `${menuId}-trigger`;
  const labelId = `${menuId}-label`;
  const current = options.find((item) => item.value === value)?.label ?? "";

  function openMenu() {
    if (disabled || !options.length) return;
    setActiveIndex(
      Math.max(
        0,
        options.findIndex((item) => item.value === value),
      ),
    );
    setOpen(true);
  }

  function closeMenu() {
    setOpen(false);
    trigger.current?.focus();
  }

  useLayoutEffect(() => {
    if (open) {
      root.current?.querySelectorAll<HTMLButtonElement>('[role="option"]')[activeIndex]?.focus();
    }
  }, [open, activeIndex]);

  function onKey(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape" && open) {
      event.preventDefault();
      event.stopPropagation();
      closeMenu();
    } else if (event.key === "Tab" && open) {
      closeMenu();
    } else if (["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) {
      event.preventDefault();
      if (!open) {
        openMenu();
      } else if (options.length) {
        setActiveIndex((index) => {
          if (event.key === "Home") return 0;
          if (event.key === "End") return options.length - 1;
          return (index + (event.key === "ArrowDown" ? 1 : -1) + options.length) % options.length;
        });
      }
    }
  }

  useEffect(() => {
    function onPointer(event: MouseEvent) {
      if (!root.current?.contains(event.target as Node)) {
        setOpen(false);
      }
    }
    document.addEventListener("mousedown", onPointer);
    return () => {
      document.removeEventListener("mousedown", onPointer);
    };
  }, []);

  return (
    <div
      className={`field-select${open ? " open" : ""}`}
      ref={root}
      onKeyDown={onKey}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false);
      }}
    >
      {label ? (
        <span id={labelId} hidden>
          {label}
        </span>
      ) : null}
      <button
        ref={trigger}
        id={triggerId}
        className="field-select-trigger"
        type="button"
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        aria-labelledby={label ? `${labelId} ${triggerId}` : undefined}
        onClick={() => (open ? closeMenu() : openMenu())}
      >
        {current || "—"}
      </button>
      {open && !disabled ? (
        <ul
          className="field-select-menu"
          role="listbox"
          id={menuId}
          aria-labelledby={label ? labelId : triggerId}
        >
          {options.map((item, index) => (
            <li key={item.value || "empty"}>
              <button
                className={`field-select-option${item.value === value ? " selected" : ""}`}
                type="button"
                role="option"
                tabIndex={-1}
                aria-selected={item.value === value}
                onFocus={() => setActiveIndex(index)}
                onClick={() => {
                  onChange(item.value);
                  closeMenu();
                }}
              >
                {item.label}
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
