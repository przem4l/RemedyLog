import { useLayoutEffect, useRef, type TextareaHTMLAttributes } from "react";

export function AutosizeTextarea({
  value,
  ...props
}: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  const ref = useRef<HTMLTextAreaElement>(null);

  useLayoutEffect(() => {
    const field = ref.current;
    if (!field) {
      return;
    }
    field.style.height = "auto";
    field.style.height = `${field.scrollHeight}px`;
  }, [value]);

  return <textarea {...props} ref={ref} value={value} rows={1} />;
}
