import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Rocket, Sparkles } from "lucide-react";
import { tasksApi } from "@/api/endpoints";
import type { VCSIssueDTO } from "@/api/types";
import { Button } from "@/components/ui/button";
import { IssuePicker } from "@/components/vcs/IssuePicker";
import { RepositoryPicker } from "@/components/vcs/RepositoryPicker";

interface TaskComposerProps {
  initialRepo?: string;
  submitLabel?: string;
  showTemplates?: boolean;
  onCancel?: () => void;
  onSuccess?: (executionID: string) => void;
}

const STARTER_TEMPLATES = [
  {
    label: "Add unit tests",
    title: "Add unit tests for core handlers",
    prompt:
      "Identify critical untested functions in this repository, add focused table-driven unit tests covering edge cases, and run the test suite to verify everything passes.",
  },
  {
    label: "Improve README & docs",
    title: "Audit and update project documentation",
    prompt:
      "Review the README and setup instructions against the actual codebase, fix outdated commands or configuration examples, and keep the tone concise.",
  },
  {
    label: "Fix lint & type issues",
    title: "Resolve static analysis and linter warnings",
    prompt:
      "Run the repository's linter/type-checker, fix reported warnings cleanly without altering public behavior, and confirm all existing tests still pass.",
  },
];

export function TaskComposer({
  initialRepo = "",
  submitLabel = "Launch Task",
  showTemplates = false,
  onCancel,
  onSuccess,
}: TaskComposerProps) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const [repo, setRepo] = useState(initialRepo);
  const [title, setTitle] = useState("");
  const [prompt, setPrompt] = useState("");
  const [issueURL, setIssueURL] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const createMutation = useMutation({
    mutationFn: () =>
      tasksApi.create({
        repo_full_name: repo.trim(),
        title: title.trim(),
        prompt: prompt.trim(),
        workflow_id: "code-to-pr",
        github_issue_url: issueURL.trim() || undefined,
      }),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ["tasks"] });
      void queryClient.invalidateQueries({ queryKey: ["executions"] });
      if (onSuccess) {
        onSuccess(res.execution_id);
      } else {
        navigate(`/executions/${res.execution_id}`);
      }
    },
  });

  const handleSelectIssue = (issue: VCSIssueDTO | null) => {
    if (!issue) {
      setIssueURL("");
      return;
    }
    setIssueURL(issue.html_url);
    if (!title.trim()) {
      setTitle(issue.title);
    }
    if (!prompt.trim()) {
      const body = issue.body?.trim();
      setPrompt(
        body
          ? `Resolve GitHub issue #${issue.number}: ${issue.title}\n\n${body}`
          : `Resolve GitHub issue #${issue.number}: ${issue.title}`,
      );
    }
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setValidationError(null);

    const parts = repo.trim().split("/");
    if (parts.length !== 2 || !parts[0] || !parts[1] || /\s/.test(repo.trim())) {
      setValidationError("Select a repository (or enter owner/repo).");
      return;
    }
    if (!title.trim()) {
      setValidationError("Task title is required.");
      return;
    }
    if (!prompt.trim()) {
      setValidationError("Instructions are required.");
      return;
    }

    createMutation.mutate();
  };

  const errorMessage =
    validationError ??
    (createMutation.error instanceof Error ? createMutation.error.message : null);

  return (
    <form
      onSubmit={handleSubmit}
      onKeyDown={(e) => {
        if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
          e.preventDefault();
          handleSubmit(e);
        }
      }}
      className="space-y-4"
    >
      {errorMessage && (
        <div className="flex items-center gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-300">
          <AlertCircle className="h-4 w-4 shrink-0" />
          <span>{errorMessage}</span>
        </div>
      )}

      <div>
        <label
          htmlFor="composer-repo"
          className="mb-1.5 block text-xs font-medium text-slate-300"
        >
          Repository <span className="text-rose-400">*</span>
        </label>
        <RepositoryPicker
          id="composer-repo"
          value={repo}
          onChange={(nextRepo) => {
            setRepo(nextRepo);
            if (nextRepo !== repo) {
              setIssueURL("");
            }
          }}
        />
      </div>

      <div>
        <label className="mb-1.5 block text-xs font-medium text-slate-300">
          GitHub Issue <span className="text-slate-500">(optional — auto-fills title &amp; prompt)</span>
        </label>
        <IssuePicker
          repoFullName={repo}
          value={issueURL}
          onSelectIssue={handleSelectIssue}
        />
      </div>

      {showTemplates && (
        <div className="space-y-1.5">
          <span className="inline-flex items-center gap-1 text-[11px] font-medium text-slate-400">
            <Sparkles className="h-3 w-3 text-emerald-400" />
            Quick starter templates
          </span>
          <div className="flex flex-wrap gap-1.5">
            {STARTER_TEMPLATES.map((tpl) => (
              <button
                key={tpl.label}
                type="button"
                onClick={() => {
                  setTitle(tpl.title);
                  setPrompt(tpl.prompt);
                }}
                className="cursor-pointer rounded-full border border-border-subtle bg-canvas px-2.5 py-1 text-xs text-slate-300 transition-colors hover:border-emerald-500/40 hover:bg-elevated hover:text-white"
              >
                {tpl.label}
              </button>
            ))}
          </div>
        </div>
      )}

      <div>
        <label
          htmlFor="composer-title"
          className="mb-1.5 block text-xs font-medium text-slate-300"
        >
          Task Title <span className="text-rose-400">*</span>
        </label>
        <input
          id="composer-title"
          type="text"
          required
          placeholder="Add rate limiting middleware to /api/v1/tasks"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2.5 text-sm text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none"
        />
      </div>

      <div>
        <label
          htmlFor="composer-prompt"
          className="mb-1.5 block text-xs font-medium text-slate-300"
        >
          Instructions <span className="text-rose-400">*</span>
        </label>
        <textarea
          id="composer-prompt"
          rows={5}
          required
          placeholder="Describe what to build or fix, relevant files, and how to verify it..."
          value={prompt}
          onChange={(e) => setPrompt(e.target.value)}
          className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2.5 text-sm leading-relaxed text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none"
        />
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border-subtle pt-4">
        <span className="text-xs text-slate-400">
          Opens a draft pull request for human review — never auto-merged.
        </span>
        <div className="flex items-center gap-2">
          {onCancel && (
            <Button type="button" variant="secondary" size="sm" onClick={onCancel}>
              Cancel
            </Button>
          )}
          <Button type="submit" size="sm" disabled={createMutation.isPending}>
            <Rocket className="h-3.5 w-3.5" />
            {createMutation.isPending ? "Launching..." : submitLabel}
            <kbd className="ml-1 hidden rounded bg-slate-950/25 px-1 py-0.5 font-mono text-[10px] sm:inline">
              ⌘↵
            </kbd>
          </Button>
        </div>
      </div>
    </form>
  );
}
