import { Navigate, Route, Routes, useParams } from "react-router";

import { AppShell } from "./components/AppShell";
import { RequireRole } from "./components/RequireRole";
import { AnalyticsPage } from "./pages/AnalyticsPage";
import { ChangePasswordPage } from "./pages/ChangePasswordPage";
import { ForgotPasswordPage } from "./pages/ForgotPasswordPage";
import { HandoversPage } from "./pages/HandoversPage";
import { HomePage } from "./pages/HomePage";
import { LoginPage } from "./pages/LoginPage";
import { MePage } from "./pages/MePage";
import { NewTicketPage } from "./pages/NewTicketPage";
import { ResetPasswordPage } from "./pages/ResetPasswordPage";
import { SettingsHoursPage } from "./pages/SettingsHoursPage";
import { SettingsLimitsPage } from "./pages/SettingsLimitsPage";
import { SettingsPage } from "./pages/SettingsPage";
import { SettingsRoutingPage } from "./pages/SettingsRoutingPage";
import { SettingsSlaPage } from "./pages/SettingsSlaPage";
import { SettingsUsersPage } from "./pages/SettingsUsersPage";
import { SettingsVipPage } from "./pages/SettingsVipPage";
import { TicketPage } from "./pages/TicketPage";
import { TrashPage } from "./pages/TrashPage";

function MeRedirect() {
  const { id } = useParams();
  return <Navigate to={id ? `/account/${id}` : "/account"} replace />;
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/change-password" element={<ChangePasswordPage />} />
      <Route path="/forgot-password" element={<ForgotPasswordPage />} />
      <Route path="/reset-password" element={<ResetPasswordPage />} />
      <Route element={<AppShell />}>
        <Route path="/" element={<HomePage />} />
        <Route path="/trash" element={<TrashPage />} />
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
              <AnalyticsPage />
            </RequireRole>
          }
        />
        <Route
          path="/settings"
          element={
            <RequireRole min="senior">
              <SettingsPage />
            </RequireRole>
          }
        />
        <Route
          path="/settings/sla"
          element={
            <RequireRole min="senior">
              <SettingsSlaPage />
            </RequireRole>
          }
        />
        <Route
          path="/settings/hours"
          element={
            <RequireRole min="senior">
              <SettingsHoursPage />
            </RequireRole>
          }
        />
        <Route
          path="/settings/routing"
          element={
            <RequireRole min="senior">
              <SettingsRoutingPage />
            </RequireRole>
          }
        />
        <Route
          path="/settings/limits"
          element={
            <RequireRole min="senior">
              <SettingsLimitsPage />
            </RequireRole>
          }
        />
        <Route
          path="/settings/vip"
          element={
            <RequireRole min="admin">
              <SettingsVipPage />
            </RequireRole>
          }
        />
        <Route
          path="/settings/users"
          element={
            <RequireRole min="admin">
              <SettingsUsersPage />
            </RequireRole>
          }
        />
        <Route path="/account" element={<MePage />} />
        <Route path="/account/password" element={<MePage />} />
        <Route path="/account/activity" element={<MePage />} />
        <Route path="/account/:id" element={<MePage />} />
        <Route path="/me" element={<Navigate to="/account" replace />} />
        <Route path="/me/:id" element={<MeRedirect />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
