import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, ArrowLeft } from "lucide-react";
import { tasksApi } from "@/api/endpoints";
import { Button } from "@/components/ui/button";

export function NewTaskPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const [repo, setRepo] = useState("");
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
      navigate(`/executions/${res.execution_id}`);
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setValidationError(null);

    const parts = repo.trim().split("/");
    if (parts.length !== 2 || !parts[0] || !parts[1] || /\s/.test(repo.trim())) {
      setValidationError("Repository must be in owner/repo format.");
      return;
    }
    if (!title.trim()) {
      setValidationError("Task title is required.");
      return;
    }
    if (!prompt.trim()) {
      setValidationError("Engineering instructions are required.");
      return;
    }

    createMutation.mutate();
  };

  const errorMessage =
    validationError ??
    (createMutation.error instanceof Error ? createMutation.error.message : null);

  return (
    <div className="mx-auto max-w-3xl space-y-6 px-6 py-7">
      <div className="flex items-center gap-3">
        <Link to="/tasks">
          <Button variant="secondary" size="sm">
            <ArrowLeft className="h-3.5 w-3.5" />
            Back
          </Button>
        </Link>
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-white">
            Create Engineering Task
          </h1>
          <p className="text-sm text-slate-400">
            Atomically queues a River job and boots an isolated Docker sandbox.
          </p>
        </div>
      </div>

      <form
        onSubmit={handleSubmit}
        className="space-y-5 rounded-xl border border-border-subtle bg-surface p-6"
      >
        {errorMessage && (
          <div className="flex items-center gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-300">
            <AlertCircle className="h-4 w-4 shrink-0" />
            <span>{errorMessage}</span>
          </div>
        )}

        <div>
          <label
            htmlFor="task-repo"
            className="mb-1.5 block text-xs font-medium text-slate-300"
          >
            Repository <span className="text-rose-400">*</span>
          </label>
          <input
            id="task-repo"
            type="text"
            placeholder="owner/repo"
            value={repo}
            onChange={(e) => setRepo(e.target.value)}
            className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2.5 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
          />
          <p className="mt-1 text-[11px] text-slate-500">
            Must be accessible by the organization GitHub App or PAT configured in Settings.
          </p>
        </div>

        <div>
          <label
            htmlFor="task-title"
            className="mb-1.5 block text-xs font-medium text-slate-300"
          >
            Task Title <span className="text-rose-400">*</span>
          </label>
          <input
            id="task-title"
            type="text"
            placeholder="Add rate limiting middleware to /api/v1/tasks"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2.5 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
          />
        </div>

        <div>
          <label
            htmlFor="task-prompt"
            className="mb-1.5 block text-xs font-medium text-slate-300"
          >
            Engineering Instructions (Prompt) <span className="text-rose-400">*</span>
          </label>
          <textarea
            id="task-prompt"
            rows={6}
            placeholder="Describe the desired behavior, files or endpoints involved, and tests to run..."
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2.5 text-sm leading-relaxed text-slate-100 focus:border-emerald-500 focus:outline-none"
          />
        </div>

        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div>
            <label
              htmlFor="task-issue"
              className="mb-1.5 block text-xs font-medium text-slate-300"
            >
              GitHub Issue URL <span className="text-slate-500">(optional)</span>
            </label>
            <input
              id="task-issue"
              type="url"
              placeholder="https://github.com/owner/repo/issues/123"
              value={issueURL}
              onChange={(e) => setIssueURL(e.target.value)}
              className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
            />
          </div>
          <div>
            <label
              htmlFor="task-workflow"
              className="mb-1.5 block text-xs font-medium text-slate-300"
            >
              Workflow
            </label>
            <input
              id="task-workflow"
              type="text"
              value="code-to-pr"
              readOnly
              className="w-full cursor-not-allowed rounded-lg border border-border-subtle bg-elevated px-3.5 py-2 font-mono text-sm text-slate-400"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border-subtle pt-4">
          <span className="text-xs text-slate-400">
            Pull requests are opened for human review and never auto-merged.
          </span>
          <div className="flex items-center gap-2.5">
            <Link to="/tasks">
              <Button variant="secondary">Cancel</Button>
            </Link>
            <Button type="submit" disabled={createMutation.isPending}>
              {createMutation.isPending ? "Launching..." : "Launch Execution"}
            </Button>
          </div>
        </div>
      </form>
    </div>
  );
}
