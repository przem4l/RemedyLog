import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { useNavigate } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { AttachDropzone } from "../components/AttachDropzone";
import { AutosizeTextarea } from "../components/AutosizeTextarea";
import { Select } from "../components/Select";
import type { CategorySuggestion } from "../types/api";
import {
  attachRejectMessage,
  createTicketFlash,
  takeAllowedImages,
  uploadAfterCreate,
} from "../tickets/attachments";
import {
  applyCategorySuggestion,
  clipForSuggest,
  matchesSuggestion,
  readyForSuggest,
  subcategoriesFor,
  suggestDebounceMs,
  suggestionHintText,
  suggestionIsWeak,
  ticketCategoryNames,
  ticketPriorities,
} from "../tickets/catalog";

export function NewTicketPage() {
  const { client } = useAuth();
  const navigate = useNavigate();
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [priority, setPriority] = useState<(typeof ticketPriorities)[number]>("Low");
  const [category, setCategory] = useState(ticketCategoryNames[0]);
  const [subcategory, setSubcategory] = useState(subcategoriesFor(ticketCategoryNames[0])[0] ?? "");
  const [suggestion, setSuggestion] = useState<CategorySuggestion | null>(null);
  const [error, setError] = useState("");
  const [attachError, setAttachError] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState(false);
  const userPicked = useRef(false);
  const subs = useMemo(() => subcategoriesFor(category), [category]);
  const suggestionMatch = Boolean(
    suggestion && matchesSuggestion(category, subcategory, suggestion),
  );

  useEffect(() => {
    if (!readyForSuggest(title, description)) {
      return;
    }

    let cancelled = false;
    const timer = window.setTimeout(() => {
      void client
        .suggestCategory(title.trim(), clipForSuggest(description))
        .then((next) => {
          if (cancelled) {
            return;
          }
          setSuggestion(next);
          if (!userPicked.current) {
            const applied = applyCategorySuggestion(next);
            setCategory(applied.category);
            setSubcategory(applied.subcategory);
          }
        })
        .catch(() => {
          // ML failure must not block create.
        });
    }, suggestDebounceMs);

    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [client, title, description]);

  function pickCategory(next: (typeof ticketCategoryNames)[number]) {
    userPicked.current = true;
    setCategory(next);
    setSubcategory(subcategoriesFor(next)[0] ?? "");
  }

  function applySuggestion() {
    if (!suggestion) {
      return;
    }
    const applied = applyCategorySuggestion(suggestion);
    userPicked.current = false;
    setCategory(applied.category);
    setSubcategory(applied.subcategory);
  }

  function addFiles(next: FileList | File[]) {
    const taken = takeAllowedImages(next);
    if (taken.allowed.length > 0) {
      setFiles((prev) => [...prev, ...taken.allowed]);
    }
    setAttachError(taken.rejected ? attachRejectMessage : "");
  }

  function dropFile(index: number) {
    setFiles((prev) => prev.filter((_, i) => i !== index));
  }

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setError("");
    setBusy(true);
    try {
      const ticket = await client.createTicket({
        title: title.trim(),
        description: description.trim(),
        priority,
        category,
        subcategory: subs.length > 0 ? subcategory : null,
      });
      const attachFailed = await uploadAfterCreate(files, (file) =>
        client.uploadAttachment(ticket.id, file),
      );
      navigate(`/tickets/${ticket.id}`, {
        replace: true,
        state: {
          flash: createTicketFlash(Boolean(ticket.assigned_to), attachFailed),
        },
      });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="page page-app">
      <div className="page-col">
        <h1 className="queue-title">New ticket</h1>
        <form className="ticket-create" onSubmit={(event) => void onSubmit(event)}>
          {error ? <p className="error">{error}</p> : null}
          <label className="field">
            <span>Title</span>
            <input
              value={title}
              onChange={(event) => setTitle(event.target.value)}
              maxLength={255}
              required
            />
          </label>
          <label className="field ticket-create-body">
            <span>Description</span>
            <div className="ticket-panel">
              <AutosizeTextarea
                value={description}
                onChange={(event) => setDescription(event.target.value)}
                maxLength={10000}
                required
              />
            </div>
          </label>
          <div className="queue-facets ticket-create-facets">
            <label className="field">
              <span>Priority</span>
              <Select
                value={priority}
                onChange={(next) => setPriority(next as (typeof ticketPriorities)[number])}
                options={ticketPriorities.map((item) => ({ value: item, label: item }))}
              />
            </label>
            <label className="field">
              <span>Category</span>
              <Select
                value={category}
                onChange={(next) => pickCategory(next as (typeof ticketCategoryNames)[number])}
                options={ticketCategoryNames.map((item) => ({ value: item, label: item }))}
              />
            </label>
            {subs.length > 0 ? (
              <label className="field">
                <span>Subcategory</span>
                <Select
                  value={subcategory}
                  onChange={(next) => {
                    userPicked.current = true;
                    setSubcategory(next);
                  }}
                  options={subs.map((item) => ({ value: item, label: item }))}
                />
              </label>
            ) : null}
          </div>
          {suggestion ? (
            <p className={`field-hint${suggestionIsWeak(suggestion) ? " weak" : ""}`}>
              <span>{suggestionHintText(suggestion, suggestionMatch)}</span>
              {!suggestionMatch ? (
                <button className="link" type="button" onClick={applySuggestion}>
                  Apply
                </button>
              ) : null}
            </p>
          ) : null}
          <section className="ticket-create-attach" aria-label="Attachments">
            <h2 className="ticket-section">Attachments</h2>
            {files.length > 0 ? (
              <ul className="attach-pending">
                {files.map((file, index) => (
                  <li key={`${file.name}-${file.size}-${index}`} className="attach-pending-item">
                    <span>{file.name}</span>
                    <button
                      className="pill pill-inline"
                      type="button"
                      disabled={busy}
                      onClick={() => dropFile(index)}
                    >
                      Remove
                    </button>
                  </li>
                ))}
              </ul>
            ) : null}
            {attachError ? <p className="error">{attachError}</p> : null}
            <AttachDropzone busy={busy} onFiles={addFiles} />
          </section>
          <button className="pill ticket-create-submit" type="submit" disabled={busy}>
            Create
          </button>
        </form>
      </div>
    </main>
  );
}
