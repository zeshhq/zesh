import type { ReactNode } from "react";
import { Link, Navigate, Route, Routes } from "react-router-dom";
import { AppShell } from "./components/layout/AppShell";
import { useAuth } from "./components/layout/AuthContext";
import { ExecutionDetailPage } from "./pages/ExecutionDetailPage";
import { ExecutionsPage } from "./pages/ExecutionsPage";
import { LoginPage } from "./pages/LoginPage";
import { NewTaskPage } from "./pages/NewTaskPage";
import { OnboardingPage } from "./pages/OnboardingPage";
import { SettingsPage } from "./pages/SettingsPage";
import { TasksPage } from "./pages/TasksPage";
import { useSetupStatus } from "./hooks/useSetupStatus";

function RequireAuth({ children }: { children: ReactNode }) {
  const { user, isLoading } = useAuth();
  if (isLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-canvas font-mono text-xs text-slate-400">
        Loading session...
      </div>
    );
  }
  if (!user) {
    return <Navigate to="/login" replace />;
  }
  return <>{children}</>;
}

function RequireAdmin({ children }: { children: ReactNode }) {
  const { user } = useAuth();
  if (user && user.role !== "owner" && user.role !== "admin") {
    return <Navigate to="/tasks" replace />;
  }
  return <>{children}</>;
}

function IndexRedirect() {
  const setup = useSetupStatus();
  if (setup.isLoading) {
    return (
      <div className="flex min-h-[60vh] items-center justify-center font-mono text-xs text-slate-400">
        Loading workspace...
      </div>
    );
  }
  if (setup.isAdmin && !setup.dismissed && setup.completedCount === 0) {
    return <Navigate to="/onboarding" replace />;
  }
  return <Navigate to="/tasks" replace />;
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route
        path="/"
        element={
          <RequireAuth>
            <AppShell />
          </RequireAuth>
        }
      >
        <Route index element={<IndexRedirect />} />
        <Route
          path="onboarding"
          element={
            <RequireAdmin>
              <OnboardingPage />
            </RequireAdmin>
          }
        />
        <Route path="tasks" element={<TasksPage />} />
        <Route path="tasks/new" element={<NewTaskPage />} />
        <Route path="executions" element={<ExecutionsPage />} />
        <Route path="executions/:id" element={<ExecutionDetailPage />} />
        <Route
          path="settings"
          element={
            <RequireAdmin>
              <SettingsPage />
            </RequireAdmin>
          }
        />
        <Route
          path="*"
          element={
            <div className="mx-auto flex max-w-md flex-col items-center justify-center space-y-3 px-6 py-24 text-center">
              <div className="font-mono text-xs uppercase tracking-wider text-slate-500">
                404
              </div>
              <h1 className="text-lg font-semibold text-white">Page not found</h1>
              <p className="text-sm text-slate-400">
                The page you requested does not exist in this workspace.
              </p>
              <Link
                to="/tasks"
                className="inline-flex items-center rounded-lg bg-emerald-500 px-3.5 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400"
              >
                Back to Tasks
              </Link>
            </div>
          }
        />
      </Route>
      <Route path="*" element={<Navigate to="/tasks" replace />} />
    </Routes>
  );
}
