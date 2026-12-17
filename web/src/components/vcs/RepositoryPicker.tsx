import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  Check,
  ChevronDown,
  GitBranch,
  Globe,
  Loader2,
  Lock,
  RefreshCw,
  Search,
} from "lucide-react";
import { vcsApi } from "@/api/endpoints";
import type { VCSRepositoryDTO } from "@/api/types";
import { cn, formatRelativeTime } from "@/lib/utils";

interface RepositoryPickerProps {
  value: string;
  onChange: (repoFullName: string, repo?: VCSRepositoryDTO) => void;
  id?: string;
  disabled?: boolean;
}

export function RepositoryPicker({
  value,
  onChange,
  id = "repo-picker",
  disabled = false,
}: RepositoryPickerProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [highlightIdx, setHighlightIdx] = useState(0);
  const [manualMode, setManualMode] = useState(false);
  const containerRef = useRef<HTMLDivElement>(null);
  const searchInputRef = useRef<HTMLInputElement>(null);

  const reposQuery = useQuery({
    queryKey: ["vcs", "repositories"],
    queryFn: () => vcsApi.repositories(),
    staleTime: 60_000,
    retry: false,
  });

  const connected = reposQuery.data?.connected ?? false;
  const repositories = reposQuery.data?.repositories ?? [];

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return repositories;
    return repositories.filter(
      (r) =>
        r.full_name.toLowerCase().includes(q) ||
        (r.description ?? "").toLowerCase().includes(q) ||
        (r.language ?? "").toLowerCase().includes(q),
    );
  }, [repositories, query]);

  const selectedRepo = useMemo(
    () => repositories.find((r) => r.full_name === value),
    [repositories, value],
  );

  useEffect(() => {
    setHighlightIdx(0);
  }, [query, open]);

  useEffect(() => {
    if (open) {
      requestAnimationFrame(() => searchInputRef.current?.focus());
    }
  }, [open]);

  useEffect(() => {
    const onDocClick = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener("mousedown", onDocClick);
    return () => document.removeEventListener("mousedown", onDocClick);
  }, []);

  const selectRepo = (repo: VCSRepositoryDTO) => {
    onChange(repo.full_name, repo);
    setOpen(false);
    setQuery("");
  };

  if (reposQuery.isLoading) {
    return (
      <div className="flex items-center gap-2 rounded-lg border border-border-subtle bg-canvas px-3.5 py-2.5 text-sm text-slate-400">
        <Loader2 className="h-4 w-4 animate-spin text-emerald-400" />
        <span>Discovering accessible GitHub repositories...</span>
      </div>
    );
  }

  if (reposQuery.isError) {
    return (
      <div className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
          <span className="flex items-center gap-1.5">
            <AlertCircle className="h-3.5 w-3.5 shrink-0 text-amber-400" />
            Could not load repositories from GitHub.
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => void reposQuery.refetch()}
              className="cursor-pointer font-medium text-amber-100 underline hover:text-white"
            >
              Retry
            </button>
            <Link
              to="/onboarding"
              className="font-medium text-emerald-300 underline hover:text-emerald-200"
            >
              Reconnect GitHub
            </Link>
          </div>
        </div>
        <input
          id={id}
          type="text"
          required
          disabled={disabled}
          placeholder="owner/repo"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2.5 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
        />
      </div>
    );
  }

  if (!connected && !manualMode) {
    return (
      <div className="rounded-lg border border-border-subtle bg-canvas p-3.5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="text-xs text-slate-300">
            <p className="font-medium text-white">GitHub is not connected yet</p>
            <p className="mt-0.5 text-slate-400">
              Connect GitHub once and Zesh will automatically list every repository you can access.
            </p>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setManualMode(true)}
              className="cursor-pointer rounded-md px-2.5 py-1.5 text-xs text-slate-400 hover:bg-elevated hover:text-slate-200"
            >
              Type manually
            </button>
            <Link
              to="/onboarding"
              className="inline-flex items-center rounded-md bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-slate-950 transition-colors hover:bg-emerald-400"
            >
              Connect GitHub
            </Link>
          </div>
        </div>
      </div>
    );
  }

  if (manualMode) {
    return (
      <div className="space-y-1.5">
        <div className="flex items-center gap-2">
          <input
            id={id}
            type="text"
            required
            disabled={disabled}
            placeholder="owner/repo"
            value={value}
            onChange={(e) => onChange(e.target.value)}
            className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2.5 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
          />
          {connected && (
            <button
              type="button"
              onClick={() => setManualMode(false)}
              className="shrink-0 cursor-pointer rounded-lg border border-border-subtle bg-elevated px-2.5 py-2.5 text-xs text-slate-300 hover:text-white"
            >
              Use picker
            </button>
          )}
        </div>
      </div>
    );
  }

  return (
    <div ref={containerRef} className="relative">
      <div className="flex items-center gap-1.5">
        <button
          id={id}
          type="button"
          disabled={disabled}
          aria-haspopup="listbox"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          className={cn(
            "flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg border bg-canvas px-3.5 py-2.5 text-left text-sm transition-colors focus:outline-none",
            open
              ? "border-emerald-500 ring-1 ring-emerald-500/30"
              : "border-border-subtle hover:border-slate-600",
          )}
        >
          <span className="flex min-w-0 items-center gap-2">
            {selectedRepo ? (
              selectedRepo.private ? (
                <Lock className="h-3.5 w-3.5 shrink-0 text-amber-400/80" />
              ) : (
                <Globe className="h-3.5 w-3.5 shrink-0 text-slate-400" />
              )
            ) : (
              <Search className="h-3.5 w-3.5 shrink-0 text-slate-500" />
            )}
            {value ? (
              <span className="truncate font-mono text-slate-100">{value}</span>
            ) : (
              <span className="text-slate-500">
                Select a repository ({repositories.length} available)...
              </span>
            )}
            {selectedRepo?.default_branch && (
              <span className="hidden items-center gap-1 rounded bg-elevated px-1.5 py-0.5 font-mono text-[10px] text-slate-400 sm:inline-flex">
                <GitBranch className="h-2.5 w-2.5" />
                {selectedRepo.default_branch}
              </span>
            )}
          </span>
          <ChevronDown
            className={cn(
              "h-4 w-4 shrink-0 text-slate-400 transition-transform",
              open && "rotate-180",
            )}
          />
        </button>

        <button
          type="button"
          title="Refresh repositories from GitHub"
          onClick={() => void reposQuery.refetch()}
          disabled={reposQuery.isFetching}
          className="cursor-pointer rounded-lg border border-border-subtle bg-canvas p-2.5 text-slate-400 transition-colors hover:bg-elevated hover:text-slate-200 disabled:opacity-50"
        >
          <RefreshCw
            className={cn("h-4 w-4", reposQuery.isFetching && "animate-spin")}
          />
        </button>
      </div>

      {open && (
        <div className="absolute z-40 mt-1.5 w-full overflow-hidden rounded-xl border border-border-subtle bg-surface shadow-2xl">
          <div className="flex items-center gap-2 border-b border-border-subtle px-3 py-2">
            <Search className="h-3.5 w-3.5 shrink-0 text-slate-400" />
            <input
              ref={searchInputRef}
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") {
                  e.preventDefault();
                  setHighlightIdx((i) => Math.min(i + 1, Math.max(filtered.length - 1, 0)));
                } else if (e.key === "ArrowUp") {
                  e.preventDefault();
                  setHighlightIdx((i) => Math.max(i - 1, 0));
                } else if (e.key === "Enter") {
                  e.preventDefault();
                  if (filtered[highlightIdx]) {
                    selectRepo(filtered[highlightIdx]);
                  }
                } else if (e.key === "Escape") {
                  setOpen(false);
                }
              }}
              placeholder="Filter repositories by name or language..."
              className="w-full bg-transparent text-xs text-slate-100 placeholder:text-slate-500 focus:outline-none"
            />
          </div>

          <ul
            role="listbox"
            className="max-h-64 overflow-y-auto divide-y divide-border-subtle/50 p-1"
          >
            {filtered.length === 0 ? (
              <li className="px-3 py-5 text-center text-xs text-slate-400">
                No matching repositories found.
                <div className="mt-2">
                  <button
                    type="button"
                    onClick={() => {
                      setOpen(false);
                      setManualMode(true);
                    }}
                    className="cursor-pointer text-emerald-400 hover:underline"
                  >
                    Enter owner/repo manually
                  </button>
                </div>
              </li>
            ) : (
              filtered.map((repo, idx) => {
                const isSelected = repo.full_name === value;
                const isHighlighted = idx === highlightIdx;
                return (
                  <li key={repo.full_name}>
                    <button
                      type="button"
                      onMouseEnter={() => setHighlightIdx(idx)}
                      onClick={() => selectRepo(repo)}
                      className={cn(
                        "flex w-full cursor-pointer items-start justify-between gap-2 rounded-lg px-2.5 py-2 text-left transition-colors",
                        isHighlighted ? "bg-elevated" : "hover:bg-elevated/60",
                      )}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          {repo.private ? (
                            <Lock className="h-3 w-3 shrink-0 text-amber-400/80" />
                          ) : (
                            <Globe className="h-3 w-3 shrink-0 text-slate-500" />
                          )}
                          <span className="truncate font-mono text-xs font-medium text-slate-100">
                            {repo.full_name}
                          </span>
                          {repo.language && (
                            <span className="rounded bg-canvas px-1.5 py-0.5 text-[10px] text-slate-400">
                              {repo.language}
                            </span>
                          )}
                        </div>
                        {repo.description && (
                          <p className="mt-0.5 truncate text-[11px] text-slate-400">
                            {repo.description}
                          </p>
                        )}
                      </div>
                      <div className="flex shrink-0 items-center gap-2 pt-0.5">
                        {repo.pushed_at && (
                          <span className="font-mono text-[10px] text-slate-500">
                            {formatRelativeTime(repo.pushed_at)}
                          </span>
                        )}
                        {isSelected && (
                          <Check className="h-3.5 w-3.5 text-emerald-400" />
                        )}
                      </div>
                    </button>
                  </li>
                );
              })
            )}
          </ul>

          <div className="flex items-center justify-between border-t border-border-subtle bg-canvas/60 px-3 py-1.5 text-[11px] text-slate-500">
            <span>{repositories.length} accessible repos</span>
            <button
              type="button"
              onClick={() => {
                setOpen(false);
                setManualMode(true);
              }}
              className="cursor-pointer text-slate-400 hover:text-slate-200"
            >
              Type custom slug
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
