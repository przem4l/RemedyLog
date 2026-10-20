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
