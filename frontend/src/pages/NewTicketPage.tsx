import { useMemo, useState, type FormEvent } from "react";
import { useNavigate } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import {
  subcategoriesFor,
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
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const subs = useMemo(() => subcategoriesFor(category), [category]);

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
            onChange={(event) => {
              const next = event.target.value as (typeof ticketCategoryNames)[number];
              setCategory(next);
              setSubcategory(subcategoriesFor(next)[0] ?? "");
            }}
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
            <select value={subcategory} onChange={(event) => setSubcategory(event.target.value)} required>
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
