export function PlaceholderPage({ title }: { title: string }) {
  return (
    <main className="page page-app">
      <h1 className="brand">{title}</h1>
      <p className="muted">Coming next.</p>
    </main>
  );
}
