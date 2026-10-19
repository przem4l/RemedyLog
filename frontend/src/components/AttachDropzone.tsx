import { useState, type DragEvent } from "react";

import { attachAccept, attachHint } from "../tickets/attachments";

export function AttachDropzone({
  busy,
  onFiles,
}: {
  busy: boolean;
  onFiles: (files: FileList | File[]) => void;
}) {
  const [over, setOver] = useState(false);

  function onDrop(event: DragEvent<HTMLLabelElement>) {
    event.preventDefault();
    setOver(false);
    onFiles(event.dataTransfer.files);
  }

  return (
    <label
      className={over ? "dropzone over" : "dropzone"}
      aria-label="Attachments"
      onDragOver={(event) => {
        event.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={onDrop}
    >
      <input
        type="file"
        accept={attachAccept}
        disabled={busy}
        onChange={(event) => {
          if (event.target.files) {
            onFiles(event.target.files);
            event.target.value = "";
          }
        }}
      />
      {attachHint}
    </label>
  );
}
