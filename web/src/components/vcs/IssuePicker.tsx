import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, CircleDot, Loader2, Search, X } from "lucide-react";
import { vcsApi } from "@/api/endpoints";
import type { VCSIssueDTO } from "@/api/types";
import { cn } from "@/lib/utils";

interface IssuePickerProps {
  repoFullName: string;
  value: string;
  onSelectIssue: (issue: VCSIssueDTO | null) => void;
}

export function IssuePicker({
  repoFullName,
  value,
  onSelectIssue,
}: IssuePickerProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const containerRef = useRef<HTMLDivElement>(null);

  const validRepo = /^[^/\s]+\/[^/\s]+$/.test(repoFullName.trim());

  const issuesQuery = useQuery({
    queryKey: ["vcs", "issues", repoFullName],
    queryFn: () => vcsApi.issues(repoFullName),
    enabled: validRepo,
    staleTime: 60_000,
    retry: false,
  });

  const issues = issuesQuery.data?.issues ?? [];

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return issues;
    return issues.filter(
      (i) =>
        i.title.toLowerCase().includes(q) ||
        `#${i.number}`.includes(q) ||
        (i.labels ?? []).some((l) => l.toLowerCase().includes(q)),
    );
  }, [issues, query]);

  const selected = useMemo(
    () => issues.find((i) => i.html_url === value),
    [issues, value],
  );

  useEffect(() => {
    const onDocClick = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener("mousedown", onDocClick);
    return () => document.removeEventListener("mousedown", onDocClick);
  }, []);

  if (!validRepo) {
    return (
      <div className="rounded-lg border border-border-subtle bg-elevated/40 px-3 py-2 text-xs text-slate-500">
        Select a repository first to browse open GitHub issues.
      </div>
    );
  }

  return (
    <div ref={containerRef} className="relative">
      <div className="flex items-center gap-1.5">
        <button
          type="button"
          onClick={() => setOpen((o) => !o)}
          className={cn(
            "flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg border bg-canvas px-3 py-2 text-left text-xs transition-colors",
            open
              ? "border-emerald-500"
              : "border-border-subtle hover:border-slate-600",
          )}
        >
          <span className="flex min-w-0 items-center gap-2">
            {issuesQuery.isLoading ? (
              <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-slate-400" />
            ) : (
              <CircleDot className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
            )}
            {selected ? (
              <span className="truncate text-slate-100">
                <span className="font-mono text-slate-400">#{selected.number}</span>{" "}
                {selected.title}
              </span>
            ) : value ? (
              <span className="truncate font-mono text-slate-200">{value}</span>
            ) : (
              <span className="text-slate-500">
                {issuesQuery.isLoading
                  ? "Loading open issues..."
                  : issues.length > 0
                    ? `Import from open issue (${issues.length} open)...`
                    : "No open issues found"}
              </span>
            )}
          </span>
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-slate-400" />
        </button>

        {value && (
          <button
            type="button"
            title="Clear linked issue"
            onClick={() => onSelectIssue(null)}
            className="cursor-pointer rounded-lg border border-border-subtle bg-canvas p-2 text-slate-400 hover:bg-elevated hover:text-slate-200"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        )}
      </div>

      {open && (
        <div className="absolute z-40 mt-1.5 w-full overflow-hidden rounded-xl border border-border-subtle bg-surface shadow-2xl">
          <div className="flex items-center gap-2 border-b border-border-subtle px-3 py-2">
            <Search className="h-3.5 w-3.5 text-slate-400" />
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search issues by #number, title, or label..."
              className="w-full bg-transparent text-xs text-slate-100 placeholder:text-slate-500 focus:outline-none"
            />
          </div>
          <ul className="max-h-56 overflow-y-auto divide-y divide-border-subtle/50 p-1">
            {filtered.length === 0 ? (
              <li className="px-3 py-4 text-center text-xs text-slate-400">
                No matching open issues.
              </li>
            ) : (
              filtered.map((issue) => (
                <li key={issue.number}>
                  <button
                    type="button"
                    onClick={() => {
                      onSelectIssue(issue);
                      setOpen(false);
                      setQuery("");
                    }}
                    className="flex w-full cursor-pointer items-start justify-between gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-elevated"
                  >
                    <div className="min-w-0">
                      <div className="truncate text-xs font-medium text-slate-100">
                        <span className="mr-1.5 font-mono text-slate-400">
                          #{issue.number}
                        </span>
                        {issue.title}
                      </div>
                      {issue.labels && issue.labels.length > 0 && (
                        <div className="mt-1 flex flex-wrap gap-1">
                          {issue.labels.slice(0, 3).map((lbl) => (
                            <span
                              key={lbl}
                              className="rounded bg-canvas px-1.5 py-0.5 text-[10px] text-slate-400"
                            >
                              {lbl}
                            </span>
                          ))}
                        </div>
                      )}
                    </div>
                  </button>
                </li>
              ))
            )}
          </ul>
        </div>
      )}
    </div>
  );
}
