import { useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  Activity,
  ClipboardList,
  Plus,
  Search,
  Settings,
  Sparkles,
} from "lucide-react";
import { useAuth } from "./AuthContext";
import { cn } from "@/lib/utils";

interface CommandItem {
  id: string;
  label: string;
  hint?: string;
  shortcut?: string;
  icon: typeof Plus;
  action: () => void;
}

export function CommandPalette({
  open,
  onClose,
  onOpenNewTask,
}: {
  open: boolean;
  onClose: () => void;
  onOpenNewTask: () => void;
}) {
  const navigate = useNavigate();
  const { user } = useAuth();
  const [query, setQuery] = useState("");
  const [idx, setIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  const isAdmin = user?.role === "owner" || user?.role === "admin";

  const commands = useMemo<CommandItem[]>(() => {
    const items: CommandItem[] = [];
    if (user?.role !== "viewer") {
      items.push({
        id: "new-task",
        label: "Create Engineering Task",
        hint: "Pick a repo and launch an autonomous PR",
        shortcut: "C",
        icon: Plus,
        action: () => {
          onClose();
          onOpenNewTask();
        },
      });
    }
    items.push(
      {
        id: "tasks",
        label: "Go to Tasks",
        hint: "View and filter all engineering tasks",
        icon: ClipboardList,
        action: () => {
          onClose();
          navigate("/tasks");
        },
      },
      {
        id: "executions",
        label: "Go to Executions",
        hint: "Inspect pipeline runs and PR deliveries",
        icon: Activity,
        action: () => {
          onClose();
          navigate("/executions");
        },
      },
    );
    if (isAdmin) {
      items.push(
        {
          id: "onboarding",
          label: "Open Guided Setup",
          hint: "Connect GitHub, AI provider, and test repo discovery",
          icon: Sparkles,
          action: () => {
            onClose();
            navigate("/onboarding");
          },
        },
        {
          id: "settings",
          label: "Go to Settings",
          hint: "Manage credentials, team roles, and runtime config",
          icon: Settings,
          action: () => {
            onClose();
            navigate("/settings");
          },
        },
      );
    }
    return items;
  }, [isAdmin, navigate, onClose, onOpenNewTask, user?.role]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return commands;
    return commands.filter(
      (c) =>
        c.label.toLowerCase().includes(q) ||
        (c.hint ?? "").toLowerCase().includes(q),
    );
  }, [commands, query]);

  useEffect(() => {
    if (open) {
      setQuery("");
      setIdx(0);
      requestAnimationFrame(() => inputRef.current?.focus());
    }
  }, [open]);

  useEffect(() => {
    setIdx(0);
  }, [query]);

  if (!open) return null;

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/70 px-4 pt-24 backdrop-blur-xs"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Command palette"
        className="w-full max-w-lg overflow-hidden rounded-2xl border border-border-subtle bg-surface shadow-2xl"
      >
        <div className="flex items-center gap-2.5 border-b border-border-subtle px-4 py-3">
          <Search className="h-4 w-4 shrink-0 text-slate-400" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown") {
                e.preventDefault();
                setIdx((i) => Math.min(i + 1, Math.max(filtered.length - 1, 0)));
              } else if (e.key === "ArrowUp") {
                e.preventDefault();
                setIdx((i) => Math.max(i - 1, 0));
              } else if (e.key === "Enter") {
                e.preventDefault();
                filtered[idx]?.action();
              } else if (e.key === "Escape") {
                onClose();
              }
            }}
            placeholder="Type a command or jump to..."
            className="w-full bg-transparent text-sm text-slate-100 placeholder:text-slate-500 focus:outline-none"
          />
          <kbd className="rounded border border-border-subtle bg-canvas px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
            ESC
          </kbd>
        </div>

        <ul className="max-h-72 overflow-y-auto p-1.5">
          {filtered.length === 0 ? (
            <li className="px-3 py-6 text-center text-xs text-slate-400">
              No matching commands.
            </li>
          ) : (
            filtered.map((item, i) => {
              const Icon = item.icon;
              return (
                <li key={item.id}>
                  <button
                    type="button"
                    onMouseEnter={() => setIdx(i)}
                    onClick={item.action}
                    className={cn(
                      "flex w-full cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-2.5 text-left transition-colors",
                      i === idx ? "bg-elevated text-white" : "text-slate-300",
                    )}
                  >
                    <div className="flex min-w-0 items-center gap-2.5">
                      <Icon className="h-4 w-4 shrink-0 text-emerald-400" />
                      <div className="min-w-0">
                        <div className="truncate text-xs font-medium text-white">
                          {item.label}
                        </div>
                        {item.hint && (
                          <div className="truncate text-[11px] text-slate-400">
                            {item.hint}
                          </div>
                        )}
                      </div>
                    </div>
                    {item.shortcut && (
                      <kbd className="rounded border border-border-subtle bg-canvas px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                        {item.shortcut}
                      </kbd>
                    )}
                  </button>
                </li>
              );
            })
          )}
        </ul>
      </div>
    </div>
  );
}
