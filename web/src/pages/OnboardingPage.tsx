import { useEffect, useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  ArrowRight,
  CheckCircle2,
  Cpu,
  GitBranch,
  Rocket,
} from "lucide-react";
import { tasksApi } from "@/api/endpoints";
import { CredentialForm } from "@/components/credentials/CredentialForm";
import { Button } from "@/components/ui/button";
import { useSetupStatus } from "@/hooks/useSetupStatus";
import { cn } from "@/lib/utils";

export function OnboardingPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const setup = useSetupStatus();

  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [initializedStep, setInitializedStep] = useState(false);

  const [repo, setRepo] = useState("");
  const [title, setTitle] = useState("");
  const [prompt, setPrompt] = useState("");
  const [taskError, setTaskError] = useState<string | null>(null);

  useEffect(() => {
    if (setup.isLoading || initializedStep) return;
    if (!setup.hasGitHub) {
      setStep(1);
    } else if (!setup.hasAIProvider) {
      setStep(2);
    } else {
      setStep(3);
    }
    setInitializedStep(true);
  }, [setup.isLoading, setup.hasGitHub, setup.hasAIProvider, initializedStep]);

  const createTaskMutation = useMutation({
    mutationFn: () =>
      tasksApi.create({
        repo_full_name: repo.trim(),
        title: title.trim(),
        prompt: prompt.trim(),
        workflow_id: "code-to-pr",
      }),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ["tasks"] });
      void queryClient.invalidateQueries({ queryKey: ["executions"] });
      navigate(`/executions/${res.execution_id}`);
    },
    onError: (err) => {
      setTaskError(err instanceof Error ? err.message : "Failed to create task");
    },
  });

  const handleLaunchTask = (e: FormEvent) => {
    e.preventDefault();
    setTaskError(null);

    const parts = repo.trim().split("/");
    if (parts.length !== 2 || !parts[0] || !parts[1] || /\s/.test(repo.trim())) {
      setTaskError("Repository must be in owner/repo format.");
      return;
    }
    if (!title.trim()) {
      setTaskError("Task title is required.");
      return;
    }
    if (!prompt.trim()) {
      setTaskError("Engineering instructions are required.");
      return;
    }

    createTaskMutation.mutate();
  };

  const handleSkip = () => {
    setup.dismiss();
    navigate("/tasks");
  };

  const steps = [
    {
      num: 1 as const,
      title: "Connect GitHub",
      done: setup.hasGitHub,
      icon: GitBranch,
    },
    {
      num: 2 as const,
      title: "AI Provider",
      done: setup.hasAIProvider,
      icon: Cpu,
    },
    {
      num: 3 as const,
      title: "First Task",
      done: setup.hasFirstTask,
      icon: Rocket,
    },
  ];

  return (
    <div className="mx-auto max-w-3xl space-y-6 px-6 py-8">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <span className="font-mono text-xs uppercase tracking-wider text-emerald-400">
            Guided Setup
          </span>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-white">
            Set up your Zesh workspace
          </h1>
          <p className="mt-1 text-sm text-slate-400">
            Connect GitHub and an AI model in three quick steps to run your first autonomous PR.
          </p>
        </div>

        <Button variant="ghost" size="sm" onClick={handleSkip}>
          Skip to dashboard
        </Button>
      </div>

      {/* Stepper */}
      <div className="grid grid-cols-3 gap-3">
        {steps.map((s) => {
          const Icon = s.icon;
          const active = step === s.num;
          return (
            <button
              key={s.num}
              type="button"
              onClick={() => setStep(s.num)}
              className={cn(
                "cursor-pointer rounded-xl border p-3.5 text-left transition-colors",
                active
                  ? "border-emerald-500/50 bg-emerald-500/10"
                  : s.done
                    ? "border-emerald-500/25 bg-surface hover:bg-elevated"
                    : "border-border-subtle bg-surface hover:bg-elevated",
              )}
            >
              <div className="flex items-center justify-between">
                <span className="inline-flex items-center gap-1.5 font-mono text-xs text-slate-300">
                  <Icon className="h-3.5 w-3.5 text-emerald-400" />
                  Step {s.num}
                </span>
                {s.done && (
                  <CheckCircle2 className="h-4 w-4 text-emerald-400" />
                )}
              </div>
              <div className="mt-1.5 text-sm font-medium text-white">
                {s.title}
              </div>
            </button>
          );
        })}
      </div>

      {/* Active Step Body */}
      <div className="space-y-5 rounded-xl border border-border-subtle bg-surface p-6">
        {step === 1 && (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-base font-semibold text-white">
                  1. Connect GitHub
                </h2>
                <p className="mt-0.5 text-xs text-slate-400">
                  Used inside sandboxes to clone authorized repositories, push task branches, and open draft pull requests.
                </p>
              </div>
              {setup.hasGitHub && (
                <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-0.5 text-xs font-medium text-emerald-400">
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  Connected
                </span>
              )}
            </div>

            <CredentialForm
              allowedProviders={["github_pat", "github_app"]}
              defaultProvider="github_pat"
              submitLabel={
                setup.hasGitHub ? "Update GitHub Credential" : "Save & Continue"
              }
              onSuccess={() => setStep(2)}
            />

            {setup.hasGitHub && (
              <div className="flex justify-end">
                <Button size="sm" onClick={() => setStep(2)}>
                  Continue to AI Provider
                  <ArrowRight className="h-3.5 w-3.5" />
                </Button>
              </div>
            )}
          </>
        )}

        {step === 2 && (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-base font-semibold text-white">
                  2. Configure AI Provider
                </h2>
                <p className="mt-0.5 text-xs text-slate-400">
                  API keys are encrypted at rest with AES-256-GCM and resolved only when an execution runs.
                </p>
              </div>
              {setup.hasAIProvider && (
                <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-0.5 text-xs font-medium text-emerald-400">
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  Configured
                </span>
              )}
            </div>

            <CredentialForm
              allowedProviders={["gemini", "openai"]}
              defaultProvider="gemini"
              submitLabel={
                setup.hasAIProvider ? "Update AI Key" : "Save & Continue"
              }
              onSuccess={() => setStep(3)}
            />

            <div className="flex items-center justify-between">
              <Button variant="ghost" size="sm" onClick={() => setStep(1)}>
                ← Back
              </Button>
              {setup.hasAIProvider && (
                <Button size="sm" onClick={() => setStep(3)}>
                  Continue to First Task
                  <ArrowRight className="h-3.5 w-3.5" />
                </Button>
              )}
            </div>
          </>
        )}

        {step === 3 && (
          <form onSubmit={handleLaunchTask} className="space-y-4">
            <div>
              <h2 className="text-base font-semibold text-white">
                3. Launch Your First Task
              </h2>
              <p className="mt-0.5 text-xs text-slate-400">
                Give the coding agent a repository and clear goal. Zesh will work in an isolated Docker sandbox and open a draft PR for review.
              </p>
            </div>

            {taskError && (
              <div className="flex items-center gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
                <AlertCircle className="h-4 w-4 shrink-0" />
                <span>{taskError}</span>
              </div>
            )}

            <div>
              <label
                htmlFor="onboard-repo"
                className="mb-1 block text-xs font-medium text-slate-300"
              >
                Repository
              </label>
              <input
                id="onboard-repo"
                type="text"
                placeholder="owner/repo"
                value={repo}
                onChange={(e) => setRepo(e.target.value)}
                className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
              />
            </div>

            <div>
              <label
                htmlFor="onboard-title"
                className="mb-1 block text-xs font-medium text-slate-300"
              >
                Task Title
              </label>
              <input
                id="onboard-title"
                type="text"
                placeholder="Add unit tests for health check handler"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
              />
            </div>

            <div>
              <label
                htmlFor="onboard-prompt"
                className="mb-1 block text-xs font-medium text-slate-300"
              >
                Instructions
              </label>
              <textarea
                id="onboard-prompt"
                rows={4}
                placeholder="Describe what the agent should change and how to verify it..."
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
                className="w-full rounded-lg border border-border-subtle bg-canvas px-3.5 py-2 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
              />
            </div>

            <div className="flex items-center justify-between pt-2">
              <Button variant="ghost" size="sm" onClick={() => setStep(2)}>
                ← Back
              </Button>
              <div className="flex items-center gap-2">
                <Button variant="secondary" size="sm" onClick={handleSkip}>
                  Finish Later
                </Button>
                <Button type="submit" disabled={createTaskMutation.isPending}>
                  {createTaskMutation.isPending
                    ? "Launching..."
                    : "Launch First Execution"}
                </Button>
              </div>
            </div>
          </form>
        )}
      </div>
    </div>
  );
}
