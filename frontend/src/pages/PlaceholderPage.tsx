import { useLocation } from "react-router";

export function PlaceholderPage({ title }: { title: string }) {
  const location = useLocation();
  const flash = (location.state as { flash?: string } | null)?.flash;

  return (
    <main className="page page-app">
      <h1 className="brand">{title}</h1>
      <p className="muted">{flash ?? "Coming next."}</p>
    </main>
  );
}
