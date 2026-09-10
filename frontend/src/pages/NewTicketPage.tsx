import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { useNavigate } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import type { CategorySuggestion } from "../types/api";
import {
  applyCategorySuggestion,
  clipForSuggest,
  matchesSuggestion,
  readyForSuggest,
  subcategoriesFor,
  suggestDebounceMs,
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
  const [busy, setBusy] = useState(false);
  const userPicked = useRef(false);
  const subs = useMemo(() => subcategoriesFor(category), [category]);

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
      navigate(`/tickets/${ticket.id}`, {
        replace: true,
        state: {
          flash: ticket.assigned_to ? "Assigned automatically." : "In queue.",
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
      <h1 className="brand">New ticket</h1>
      <form onSubmit={(event) => void onSubmit(event)}>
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
        <label className="field">
          <span>Description</span>
          <textarea
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            maxLength={10000}
            required
          />
        </label>
        {suggestion ? (
          <div className="chip-row">
            <button
              type="button"
              className={
                matchesSuggestion(category, subcategory, suggestion) ? "chip active" : "chip"
              }
              onClick={applySuggestion}
            >
              Suggested
            </button>
          </div>
        ) : null}
        <label className="field">
          <span>Priority</span>
          <select
            value={priority}
            onChange={(event) => setPriority(event.target.value as (typeof ticketPriorities)[number])}
          >
            {ticketPriorities.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span>Category</span>
          <select
            value={category}
            onChange={(event) => pickCategory(event.target.value as (typeof ticketCategoryNames)[number])}
          >
            {ticketCategoryNames.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
        </label>
        {subs.length > 0 ? (
          <label className="field">
            <span>Subcategory</span>
            <select
              value={subcategory}
              onChange={(event) => {
                userPicked.current = true;
                setSubcategory(event.target.value);
              }}
              required
            >
              {subs.map((item) => (
                <option key={item} value={item}>
                  {item}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        <button className="pill" type="submit" disabled={busy}>
          Create
        </button>
      </form>
    </main>
  );
}
