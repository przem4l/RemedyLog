import { shortId } from "../tickets/format";

export function localPartLabel(email: string): string {
  const local = (email.split("@")[0] ?? "").trim();
  if (!local) {
    return "";
  }
  return local[0].toUpperCase() + local.slice(1);
}

export function formatPerson(
  id: string,
  users: { id: string; email: string }[],
  selfId = "",
): string {
  if (selfId && id === selfId) {
    return "You";
  }
  const person = users.find((user) => user.id === id);
  const name = person ? localPartLabel(person.email) : "";
  if (!name) {
    return shortId(id);
  }
  return `${name} (${shortId(id)})`;
}

/** Options for an assignee/user picker; the empty first entry means nothing is chosen yet. */
export function userPickerOptions(
  users: { id: string; email: string }[],
): { value: string; label: string }[] {
  return [
    { value: "", label: "Choose…" },
    ...users.map((user) => ({ value: user.id, label: user.email })),
  ];
}
