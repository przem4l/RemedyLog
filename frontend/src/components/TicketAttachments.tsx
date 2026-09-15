import { useEffect, useState, type DragEvent } from "react";

import type { Attachment } from "../types/api";

export function TicketAttachments({
  items,
  busy,
  error,
  onUpload,
  loadFile,
  locked = false,
}: {
  items: Attachment[];
  busy: boolean;
  error: string;
  onUpload: (file: File) => Promise<void>;
  loadFile: (id: string) => Promise<Blob>;
  locked?: boolean;
}) {
  const [previews, setPreviews] = useState<Record<string, string>>({});
  const [over, setOver] = useState(false);

  useEffect(() => {
    let cancelled = false;
    const urls: string[] = [];

    async function load() {
      const next: Record<string, string> = {};
      await Promise.all(
        items.map(async (item) => {
          try {
            const blob = await loadFile(item.id);
            const url = URL.createObjectURL(blob);
            if (cancelled) {
              URL.revokeObjectURL(url);
              return;
            }
            urls.push(url);
            next[item.id] = url;
          } catch {
            // empty surface stays if the file cannot be fetched
          }
        }),
      );
      if (!cancelled) {
        setPreviews(next);
      }
    }

    void load();
    return () => {
      cancelled = true;
      urls.forEach((url) => URL.revokeObjectURL(url));
    };
  }, [items, loadFile]);

  async function takeFiles(files: FileList | File[]) {
    if (busy) {
      return;
    }
    for (const file of Array.from(files)) {
      try {
        await onUpload(file);
      } catch {
        // parent surfaces the error
        break;
      }
    }
  }

  function onDrop(event: DragEvent<HTMLLabelElement>) {
    event.preventDefault();
    setOver(false);
    void takeFiles(event.dataTransfer.files);
  }

  return (
    <section className="attachments" aria-label="Attachments">
      {items.length === 0 ? <p className="muted">No attachments yet.</p> : null}
      {items.length > 0 ? (
        <div className="attach-grid">
          {items.map((item) => {
            const src = previews[item.id];
            return src ? (
              <a
                key={item.id}
                className="attach-thumb"
                href={src}
                target="_blank"
                rel="noreferrer"
                title={item.file_name}
              >
                <img src={src} alt={item.file_name} />
              </a>
            ) : (
              <div key={item.id} className="attach-thumb" title={item.file_name} />
            );
          })}
        </div>
      ) : null}
      {error ? <p className="error">{error}</p> : null}
      {locked ? null : (
        <label
          className={over ? "dropzone over" : "dropzone"}
          onDragOver={(event) => {
            event.preventDefault();
            setOver(true);
          }}
          onDragLeave={() => setOver(false)}
          onDrop={onDrop}
        >
          <input
            type="file"
            accept="image/jpeg,image/png,image/webp"
            disabled={busy}
            onChange={(event) => {
              if (event.target.files) {
                void takeFiles(event.target.files);
                event.target.value = "";
              }
            }}
          />
          Drop a JPEG, PNG or WEBP here
        </label>
      )}
    </section>
  );
}
