import { useState, type FormEvent } from "react";

import { formatTimestamp } from "../tickets/format";
import type { Comment, User } from "../types/api";
import { formatPerson } from "../users/display";

export function TicketThread({
  comments,
  userId,
  users,
  busy,
  error,
  onSend,
  locked = false,
}: {
  comments: Comment[];
  userId: string;
  users: User[];
  busy: boolean;
  error: string;
  onSend: (content: string) => Promise<void>;
  locked?: boolean;
}) {
  const [draft, setDraft] = useState("");

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    const content = draft.trim();
    if (!content || busy) {
      return;
    }
    try {
      await onSend(content);
      setDraft("");
    } catch {
      // parent surfaces the error
    }
  }

  return (
    <section className="thread" aria-label="Comments">
      <h2 className="ticket-section">Comments</h2>
      {comments.length === 0 ? <p className="muted">No comments yet.</p> : null}
      {comments.map((comment) => (
        <article key={comment.id} className="comment ticket-panel">
          <p className="ticket-meta">
            {formatPerson(comment.user_id, users, userId)}
            {" · "}
            {formatTimestamp(comment.created_at)}
          </p>
          <p className="comment-body">{comment.content}</p>
        </article>
      ))}
      {error ? <p className="error">{error}</p> : null}
      {locked ? null : (
        <form className="composer" onSubmit={(event) => void onSubmit(event)}>
          <label className="field composer-field">
            <span>Comment</span>
            <textarea
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              placeholder="Add a comment…"
              maxLength={5000}
              required
              rows={1}
            />
          </label>
          <button className="pill" type="submit" disabled={busy || draft.trim().length === 0}>
            Send
          </button>
        </form>
      )}
    </section>
  );
}
