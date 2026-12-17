import { useEffect, useState } from "react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  ClipboardList,
  Command,
  LogOut,
  Menu,
  Plus,
  Settings,
  Sparkles,
  Terminal,
  X,
} from "lucide-react";
import { executionsApi, healthApi } from "@/api/endpoints";
import { QuickCreateTaskModal } from "@/components/tasks/QuickCreateTaskModal";
import { useSetupStatus } from "@/hooks/useSetupStatus";
import { cn } from "@/lib/utils";
import { useAuth } from "./AuthContext";
import { CommandPalette } from "./CommandPalette";

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return (
    tag === "INPUT" ||
    tag === "TEXTAREA" ||
    tag === "SELECT" ||
    target.isContentEditable
  );
}

export function AppShell() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const [mobileOpen, setMobileOpen] = useState(false);
  const [quickCreateOpen, setQuickCreateOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);

  const readyQuery = useQuery({
    queryKey: ["health", "ready"],
    queryFn: () => healthApi.ready(),
    refetchInterval: 30_000,
    retry: false,
  });

  const activeExecsQuery = useQuery({
    queryKey: ["executions", "active-count"],
    queryFn: async () => {
      const res = await executionsApi.list({ limit: 20 });
      return res.executions.filter(
        (e) => e.status === "running" || e.status === "pending",
      ).length;
    },
    refetchInterval: 10_000,
  });

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((v) => !v);
        return;
      }
      if (
        !e.metaKey &&
        !e.ctrlKey &&
        !e.altKey &&
        e.key.toLowerCase() === "c" &&
        !isEditableTarget(e.target) &&
        !paletteOpen &&
        user?.role !== "viewer"
      ) {
        e.preventDefault();
        setQuickCreateOpen(true);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [paletteOpen, user?.role]);

  const isAdmin = user?.role === "owner" || user?.role === "admin";
  const setup = useSetupStatus();
  const isReady = readyQuery.data?.status === "ready";
  const liveCount = activeExecsQuery.data ?? 0;

  const initials = (user?.github_login ?? "ZU")
    .slice(0, 2)
    .toUpperCase();

  const handleLogout = async () => {
    await logout();
    navigate("/login", { replace: true });
  };

  const navContent = (
    <div className="flex h-full flex-col justify-between bg-surface">
      <div>
        <div className="flex h-14 items-center justify-between border-b border-border-subtle px-4">
          <div className="flex items-center gap-2.5">
            <div className="flex h-7 w-7 items-center justify-center rounded-md border border-emerald-500/30 bg-emerald-500/15 text-emerald-400">
              <Terminal className="h-4 w-4" />
            </div>
            <span className="font-semibold tracking-tight text-white">Zesh</span>
          </div>
          <span
            className={cn(
              "inline-flex items-center gap-1.5 font-mono text-[11px]",
              isReady ? "text-emerald-400" : "text-amber-400",
            )}
            title={isReady ? "API & PostgreSQL ready" : "Checking readiness"}
          >
            <span
              className={cn(
                "h-1.5 w-1.5 rounded-full",
                isReady ? "bg-emerald-400" : "bg-amber-400",
              )}
            />
            {isReady ? "ready" : "init"}
          </span>
        </div>

        <div className="space-y-2 p-3">
          {user?.role !== "viewer" && (
            <button
              type="button"
              onClick={() => {
                setMobileOpen(false);
                setQuickCreateOpen(true);
              }}
              className="flex w-full cursor-pointer items-center justify-between rounded-lg bg-emerald-500 px-3 py-2 text-sm font-semibold text-slate-950 transition-colors hover:bg-emerald-400"
            >
              <span className="inline-flex items-center gap-2">
                <Plus className="h-4 w-4" />
                New Task
              </span>
              <kbd className="rounded bg-slate-950/20 px-1.5 py-0.5 font-mono text-[10px]">
                C
              </kbd>
            </button>
          )}

          <button
            type="button"
            onClick={() => {
              setMobileOpen(false);
              setPaletteOpen(true);
            }}
            className="flex w-full cursor-pointer items-center justify-between rounded-lg border border-border-subtle bg-canvas px-2.5 py-1.5 text-xs text-slate-400 transition-colors hover:border-slate-700 hover:text-slate-200"
          >
            <span className="inline-flex items-center gap-1.5">
              <Command className="h-3.5 w-3.5" />
              Quick actions...
            </span>
            <kbd className="font-mono text-[10px] text-slate-500">⌘K</kbd>
          </button>
        </div>

        <nav className="space-y-0.5 px-2 text-sm" aria-label="Primary navigation">
          <NavLink
            to="/tasks"
            onClick={() => setMobileOpen(false)}
            className={({ isActive }) =>
              cn(
                "flex items-center justify-between rounded-md px-3 py-2 transition-colors",
                isActive
                  ? "bg-elevated font-medium text-white"
                  : "text-slate-400 hover:bg-elevated/50 hover:text-slate-200",
              )
            }
          >
            <span className="flex items-center gap-2.5">
              <ClipboardList className="h-4 w-4" />
              Tasks
            </span>
          </NavLink>

          <NavLink
            to="/executions"
            onClick={() => setMobileOpen(false)}
            className={({ isActive }) =>
              cn(
                "flex items-center justify-between rounded-md px-3 py-2 transition-colors",
                isActive
                  ? "bg-elevated font-medium text-white"
                  : "text-slate-400 hover:bg-elevated/50 hover:text-slate-200",
              )
            }
          >
            <span className="flex items-center gap-2.5">
              <Activity className="h-4 w-4" />
              Executions
            </span>
            {liveCount > 0 && (
              <span className="inline-flex items-center gap-1 rounded-full bg-blue-500/15 px-1.5 py-0.5 font-mono text-[10px] text-blue-400">
                <span className="h-1.5 w-1.5 rounded-full bg-blue-400 animate-live" />
                {liveCount} live
              </span>
            )}
          </NavLink>

          {isAdmin && (
            <NavLink
              to="/onboarding"
              onClick={() => setMobileOpen(false)}
              className={({ isActive }) =>
                cn(
                  "flex items-center justify-between rounded-md px-3 py-2 transition-colors",
                  isActive
                    ? "bg-elevated font-medium text-white"
                    : setup.isComplete
                      ? "text-slate-400 hover:bg-elevated/50 hover:text-slate-200"
                      : "text-emerald-300/90 hover:bg-elevated/50 hover:text-emerald-200",
                )
              }
            >
              <span className="flex items-center gap-2.5">
                <Sparkles className="h-4 w-4" />
                Setup Guide
              </span>
              {!setup.isComplete && (
                <span className="font-mono text-[11px] text-emerald-400">
                  {setup.completedCount}/3
                </span>
              )}
            </NavLink>
          )}

          {isAdmin && (
            <NavLink
              to="/settings"
              onClick={() => setMobileOpen(false)}
              className={({ isActive }) =>
                cn(
                  "flex items-center justify-between rounded-md px-3 py-2 transition-colors",
                  isActive
                    ? "bg-elevated font-medium text-white"
                    : "text-slate-400 hover:bg-elevated/50 hover:text-slate-200",
                )
              }
            >
              <span className="flex items-center gap-2.5">
                <Settings className="h-4 w-4" />
                Settings
              </span>
            </NavLink>
          )}
        </nav>
      </div>

      <div className="border-t border-border-subtle p-3">
        <div className="flex items-center justify-between rounded-lg border border-border-subtle bg-canvas px-2.5 py-2">
          <div className="flex min-w-0 items-center gap-2.5">
            <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full border border-slate-700 bg-slate-800 font-mono text-xs font-semibold text-emerald-400">
              {initials}
            </div>
            <div className="min-w-0">
              <div className="truncate text-xs font-medium text-slate-200">
                {user?.github_login}
              </div>
              <div className="font-mono text-[10px] text-slate-400">
                role: {user?.role}
              </div>
            </div>
          </div>
          <button
            type="button"
            onClick={handleLogout}
            title="Sign out"
            className="cursor-pointer rounded p-1 text-slate-400 transition-colors hover:bg-surface hover:text-slate-200"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </div>
    </div>
  );

  return (
    <div className="flex min-h-screen bg-canvas text-slate-100">
      {/* Desktop sidebar */}
      <aside className="hidden w-60 shrink-0 border-r border-border-subtle md:block">
        <div className="sticky top-0 h-screen">{navContent}</div>
      </aside>

      {/* Mobile header & drawer */}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 items-center justify-between border-b border-border-subtle bg-surface px-4 md:hidden">
          <div className="flex items-center gap-2">
            <Terminal className="h-4 w-4 text-emerald-400" />
            <span className="font-semibold text-white">Zesh</span>
          </div>
          <div className="flex items-center gap-1.5">
            {user?.role !== "viewer" && (
              <button
                type="button"
                onClick={() => setQuickCreateOpen(true)}
                className="inline-flex cursor-pointer items-center gap-1 rounded-md bg-emerald-500 px-2.5 py-1.5 text-xs font-semibold text-slate-950"
              >
                <Plus className="h-3.5 w-3.5" />
                New
              </button>
            )}
            <button
              type="button"
              onClick={() => setMobileOpen((o) => !o)}
              aria-label="Toggle navigation"
              className="cursor-pointer rounded-md p-1.5 text-slate-300 hover:bg-elevated"
            >
              {mobileOpen ? <X className="h-5 w-5" /> : <Menu className="h-5 w-5" />}
            </button>
          </div>
        </header>

        {mobileOpen && (
          <div className="fixed inset-0 z-40 flex md:hidden">
            <div className="w-64 border-r border-border-subtle">{navContent}</div>
            <button
              type="button"
              aria-label="Close navigation"
              onClick={() => setMobileOpen(false)}
              className="flex-1 bg-black/60"
            />
          </div>
        )}

        <main className="min-w-0 flex-1">
          <Outlet />
        </main>
      </div>

      <QuickCreateTaskModal
        open={quickCreateOpen}
        onClose={() => setQuickCreateOpen(false)}
      />
      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        onOpenNewTask={() => setQuickCreateOpen(true)}
      />
    </div>
  );
}
