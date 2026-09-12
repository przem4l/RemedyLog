import { Navigate, Route, Routes } from "react-router";

import { AppShell } from "./components/AppShell";
import { RequireRole } from "./components/RequireRole";
import { ChangePasswordPage } from "./pages/ChangePasswordPage";
import { HandoversPage } from "./pages/HandoversPage";
import { HomePage } from "./pages/HomePage";
import { LoginPage } from "./pages/LoginPage";
import { MePage } from "./pages/MePage";
import { NewTicketPage } from "./pages/NewTicketPage";
import { PlaceholderPage } from "./pages/PlaceholderPage";
import { TicketPage } from "./pages/TicketPage";

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/change-password" element={<ChangePasswordPage />} />
      <Route element={<AppShell />}>
        <Route path="/" element={<HomePage />} />
        <Route path="/tickets/new" element={<NewTicketPage />} />
        <Route path="/tickets/:id" element={<TicketPage />} />
        <Route
          path="/handovers"
          element={
            <RequireRole min="junior">
              <HandoversPage />
            </RequireRole>
          }
        />
        <Route
          path="/analytics"
          element={
            <RequireRole min="senior">
              <PlaceholderPage title="Analytics" />
            </RequireRole>
          }
        />
        <Route
          path="/settings"
          element={
            <RequireRole min="senior">
              <PlaceholderPage title="Settings" />
            </RequireRole>
          }
        />
        <Route path="/me" element={<MePage />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
