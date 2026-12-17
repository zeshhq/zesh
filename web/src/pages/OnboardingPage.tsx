import { useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  ArrowRight,
  Check,
  CheckCircle2,
  Cpu,
  ExternalLink,
  GitBranch,
  Github,
  Globe,
  KeyRound,
  Loader2,
  Lock,
  Rocket,
  Sparkles,
} from "lucide-react";
import { vcsApi } from "@/api/endpoints";
import {
  CredentialForm,
  type ProviderKind,
} from "@/components/credentials/CredentialForm";
import { TaskComposer } from "@/components/tasks/TaskComposer";
import { Button } from "@/components/ui/button";
import { useSetupStatus } from "@/hooks/useSetupStatus";
import { cn } from "@/lib/utils";

const AI_PROVIDERS: Array<{
  id: ProviderKind;
  name: string;
  tagline: string;
  badge?: string;
}> = [
  {
    id: "gemini",
    name: "Google Gemini",
    tagline: "Fast reasoning & large context window",
    badge: "Default",
  },
  {
    id: "openai",
    name: "OpenAI",
    tagline: "GPT-4o / o-series coding models",
  },
  {
    id: "anthropic",
    name: "Anthropic Claude",
    tagline: "Claude Sonnet & Opus models",
  },
];

export function OnboardingPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const setup = useSetupStatus();

  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [initializedStep, setInitializedStep] = useState(false);
  const [githubMode, setGithubMode] = useState<"app" | "pat">("app");
  const [githubOrg, setGithubOrg] = useState("");
  const [manifestLoading, setManifestLoading] = useState(false);
  const [manifestError, setManifestError] = useState<string | null>(null);
  const [selectedAI, setSelectedAI] = useState<ProviderKind>("gemini");

  const githubCallbackParam = searchParams.get("github");
  const githubErrorParam = searchParams.get("github_error");

  const vcsStatusQuery = useQuery({
    queryKey: ["vcs", "status"],
    queryFn: () => vcsApi.status(),
    retry: false,
  });

  const reposPreviewQuery = useQuery({
    queryKey: ["vcs", "repositories"],
    queryFn: () => vcsApi.repositories(),
    enabled: Boolean(vcsStatusQuery.data?.connected || setup.hasGitHub),
    staleTime: 60_000,
    retry: false,
  });

  useEffect(() => {
    if (githubCallbackParam === "connected") {
      void queryClient.invalidateQueries({ queryKey: ["admin", "credentials"] });
      void queryClient.invalidateQueries({ queryKey: ["vcs"] });
      setStep(1);
      setInitializedStep(true);
      searchParams.delete("github");
      setSearchParams(searchParams, { replace: true });
    }
  }, [githubCallbackParam, queryClient, searchParams, setSearchParams]);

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

  const handleOneClickGitHubApp = async () => {
    setManifestError(null);
    setManifestLoading(true);
    try {
      const cfg = await vcsApi.manifestConfig(githubOrg.trim() || undefined);
      const form = document.createElement("form");
      form.method = "POST";
      form.action = cfg.action_url;
      form.style.display = "none";

      const input = document.createElement("input");
      input.type = "hidden";
      input.name = "manifest";
      input.value = cfg.manifest;
      form.appendChild(input);

      document.body.appendChild(form);
      form.submit();
    } catch (err) {
      setManifestLoading(false);
      setManifestError(
        err instanceof Error
          ? err.message
          : "Could not start GitHub App setup.",
      );
    }
  };

  const handleSkip = () => {
    setup.dismiss();
    navigate("/tasks");
  };

  const vcsStatus = vcsStatusQuery.data;
  const previewRepos = reposPreviewQuery.data?.repositories ?? [];
  const githubConnected = Boolean(vcsStatus?.connected);

  const steps = [
    {
      num: 1 as const,
      title: "Connect GitHub",
      subtitle: githubConnected
        ? `${vcsStatus?.repo_count ?? previewRepos.length} repos discovered`
        : "Auto-discover repositories",
      done: setup.hasGitHub,
      icon: GitBranch,
    },
    {
      num: 2 as const,
      title: "AI Provider",
      subtitle: setup.hasAIProvider ? "API key configured" : "Choose coding model",
      done: setup.hasAIProvider,
      icon: Cpu,
    },
    {
      num: 3 as const,
      title: "First Task",
      subtitle: setup.hasFirstTask ? "Workspace active" : "Launch your first PR",
      done: setup.hasFirstTask,
      icon: Rocket,
    },
  ];

  return (
    <div className="mx-auto max-w-3xl space-y-6 px-4 py-6 sm:px-6 sm:py-9">
      {/* Header */}
      <div className="flex items-start justify-between gap-4">
        <div>
          <span className="inline-flex items-center gap-1.5 font-mono text-xs uppercase tracking-wider text-emerald-400">
            <Sparkles className="h-3.5 w-3.5" />
            Workspace Setup
          </span>
          <h1 className="mt-1.5 text-2xl font-semibold tracking-tight text-white">
            Get Zesh running in 2 minutes
          </h1>
          <p className="mt-1 text-sm text-slate-400">
            Connect GitHub once to auto-discover your repositories, pick an AI provider, and ship your first PR.
          </p>
        </div>

        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={handleSkip}
          className="shrink-0 text-slate-400 hover:text-white"
        >
          Skip to workspace
        </Button>
      </div>

      {/* Linear-style Stepper */}
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
        {steps.map((s) => {
          const Icon = s.icon;
          const active = step === s.num;
          return (
            <button
              key={s.num}
              type="button"
              onClick={() => setStep(s.num)}
              className={cn(
                "relative cursor-pointer rounded-xl border p-3.5 text-left transition-all",
                active
                  ? "border-emerald-500/70 bg-emerald-500/10 ring-1 ring-emerald-500/30"
                  : "border-border-subtle bg-surface hover:border-slate-700 hover:bg-elevated/60",
              )}
            >
              <div className="flex items-center justify-between">
                <span
                  className={cn(
                    "inline-flex items-center gap-1.5 font-mono text-[11px]",
                    active ? "text-emerald-300" : "text-slate-400",
                  )}
                >
                  <Icon className="h-3.5 w-3.5" />
                  Step {s.num}
                </span>
                {s.done ? (
                  <span className="flex h-4 w-4 items-center justify-center rounded-full bg-emerald-500/20 text-emerald-400">
                    <Check className="h-2.5 w-2.5" />
                  </span>
                ) : active ? (
                  <span className="h-2 w-2 rounded-full bg-emerald-400" />
                ) : null}
              </div>
              <div className="mt-1.5 text-sm font-medium text-white">
                {s.title}
              </div>
              <div className="mt-0.5 truncate text-[11px] text-slate-400">
                {s.subtitle}
              </div>
            </button>
          );
        })}
      </div>

      {/* Step Body */}
      <div className="space-y-5 rounded-2xl border border-border-subtle bg-surface p-5 sm:p-6">
        {step === 1 && (
          <>
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div>
                <h2 className="text-base font-semibold text-white">
                  Connect GitHub
                </h2>
                <p className="mt-0.5 text-xs text-slate-400">
                  Zesh automatically discovers every repository, branch, and open issue it has access to.
                </p>
              </div>
              {githubConnected && (
                <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-0.5 text-xs font-medium text-emerald-400">
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  Connected
                </span>
              )}
            </div>

            {(githubErrorParam || manifestError || vcsStatus?.error) && (
              <div className="flex items-start gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-300">
                <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                <span>{githubErrorParam ?? manifestError ?? vcsStatus?.error}</span>
              </div>
            )}

            {/* Live Connected Status & Auto-Discovered Repos Preview */}
            {githubConnected && vcsStatus && (
              <div className="space-y-3 rounded-xl border border-emerald-500/25 bg-emerald-500/5 p-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex items-center gap-3">
                    {vcsStatus.avatar_url ? (
                      <img
                        src={vcsStatus.avatar_url}
                        alt={vcsStatus.account_login ?? "GitHub"}
                        className="h-9 w-9 rounded-full border border-border-subtle"
                      />
                    ) : (
                      <div className="flex h-9 w-9 items-center justify-center rounded-full bg-elevated text-emerald-400">
                        <Github className="h-5 w-5" />
                      </div>
                    )}
                    <div>
                      <div className="flex items-center gap-2 text-sm font-medium text-white">
                        <span>{vcsStatus.account_login || "GitHub Connected"}</span>
                        <span className="rounded bg-elevated px-1.5 py-0.5 font-mono text-[10px] text-slate-300">
                          {vcsStatus.method === "github_app" ? "GitHub App" : "PAT"}
                        </span>
                      </div>
                      <p className="text-xs text-slate-400">
                        {vcsStatus.repo_count} accessible{" "}
                        {vcsStatus.repo_count === 1 ? "repository" : "repositories"} discovered
                      </p>
                    </div>
                  </div>

                  {vcsStatus.install_url && (
                    <a
                      href={vcsStatus.install_url}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 text-xs font-medium text-emerald-400 hover:text-emerald-300"
                    >
                      Manage repo access
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                </div>

                {previewRepos.length > 0 && (
                  <div className="flex flex-wrap gap-1.5 border-t border-emerald-500/15 pt-3">
                    {previewRepos.slice(0, 6).map((repo) => (
                      <span
                        key={repo.full_name}
                        className="inline-flex items-center gap-1 rounded-md border border-border-subtle bg-canvas px-2 py-1 font-mono text-[11px] text-slate-200"
                      >
                        {repo.private ? (
                          <Lock className="h-2.5 w-2.5 text-amber-400/80" />
                        ) : (
                          <Globe className="h-2.5 w-2.5 text-slate-400" />
                        )}
                        {repo.full_name}
                      </span>
                    ))}
                    {previewRepos.length > 6 && (
                      <span className="inline-flex items-center rounded-md px-2 py-1 font-mono text-[11px] text-slate-400">
                        +{previewRepos.length - 6} more
                      </span>
                    )}
                  </div>
                )}
              </div>
            )}

            {/* Mode Switcher */}
            <div className="grid grid-cols-2 gap-2 rounded-xl border border-border-subtle bg-canvas p-1">
              <button
                type="button"
                onClick={() => setGithubMode("app")}
                className={cn(
                  "flex cursor-pointer items-center justify-center gap-2 rounded-lg px-3 py-2 text-xs font-medium transition-colors",
                  githubMode === "app"
                    ? "bg-elevated text-white shadow-xs"
                    : "text-slate-400 hover:text-slate-200",
                )}
              >
                <Github className="h-3.5 w-3.5" />
                1-Click GitHub App
                <span className="hidden rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] text-emerald-300 sm:inline">
                  Recommended
                </span>
              </button>
              <button
                type="button"
                onClick={() => setGithubMode("pat")}
                className={cn(
                  "flex cursor-pointer items-center justify-center gap-2 rounded-lg px-3 py-2 text-xs font-medium transition-colors",
                  githubMode === "pat"
                    ? "bg-elevated text-white shadow-xs"
                    : "text-slate-400 hover:text-slate-200",
                )}
              >
                <KeyRound className="h-3.5 w-3.5" />
                Personal Access Token
              </button>
            </div>

            {githubMode === "app" ? (
              <div className="space-y-4 rounded-xl border border-border-subtle bg-canvas p-4">
                <div className="space-y-1">
                  <p className="text-xs font-medium text-slate-200">
                    Automatic GitHub App installation
                  </p>
                  <p className="text-xs leading-relaxed text-slate-400">
                    Click once to create a private GitHub App with the exact permissions Zesh needs (Contents, Pull Requests, Issues) and pick which repositories to grant access to — no manual App IDs or PEM keys.
                  </p>
                </div>

                <div>
                  <label
                    htmlFor="gh-org-optional"
                    className="mb-1 block text-xs font-medium text-slate-400"
                  >
                    GitHub Organization <span className="text-slate-500">(optional — leave blank for personal account)</span>
                  </label>
                  <input
                    id="gh-org-optional"
                    type="text"
                    placeholder="e.g. acme-corp"
                    value={githubOrg}
                    onChange={(e) => setGithubOrg(e.target.value)}
                    className="h-9 w-full rounded-lg border border-border-subtle bg-surface px-3 font-mono text-xs text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none"
                  />
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                  <Button
                    type="button"
                    variant={githubConnected ? "secondary" : "primary"}
                    size="sm"
                    disabled={manifestLoading}
                    onClick={handleOneClickGitHubApp}
                  >
                    {manifestLoading ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Github className="h-3.5 w-3.5" />
                    )}
                    {manifestLoading
                      ? "Redirecting to GitHub..."
                      : githubConnected
                        ? "Reconnect GitHub App"
                        : "Create & Install GitHub App"}
                  </Button>

                  {setup.hasGitHub && (
                    <Button type="button" size="sm" onClick={() => setStep(2)}>
                      Continue to AI Provider
                      <ArrowRight className="h-3.5 w-3.5" />
                    </Button>
                  )}
                </div>
              </div>
            ) : (
              <>
                <CredentialForm
                  allowedProviders={["github_pat"]}
                  defaultProvider="github_pat"
                  hideProviderSelect
                  submitVariant={setup.hasGitHub ? "secondary" : "primary"}
                  submitLabel={
                    setup.hasGitHub ? "Update Token" : "Connect with Token"
                  }
                  onSuccess={() => {
                    void vcsStatusQuery.refetch();
                    void reposPreviewQuery.refetch();
                  }}
                />
                {setup.hasGitHub && (
                  <div className="flex justify-end">
                    <Button type="button" size="sm" onClick={() => setStep(2)}>
                      Continue to AI Provider
                      <ArrowRight className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                )}
              </>
            )}
          </>
        )}

        {step === 2 && (
          <>
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h2 className="text-base font-semibold text-white">
                  Configure AI Provider
                </h2>
                <p className="mt-0.5 text-xs text-slate-400">
                  Keys are encrypted at rest with AES-256-GCM and resolved only when an execution runs.
                </p>
              </div>
              {setup.hasAIProvider && (
                <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-0.5 text-xs font-medium text-emerald-400">
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  Configured
                </span>
              )}
            </div>

            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
              {AI_PROVIDERS.map((p) => {
                const active = selectedAI === p.id;
                return (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => setSelectedAI(p.id)}
                    className={cn(
                      "cursor-pointer rounded-xl border p-3 text-left transition-all",
                      active
                        ? "border-emerald-500/60 bg-emerald-500/10"
                        : "border-border-subtle bg-canvas hover:border-slate-700",
                    )}
                  >
                    <div className="flex items-center justify-between gap-1">
                      <span className="text-xs font-semibold text-white">
                        {p.name}
                      </span>
                      {p.badge && (
                        <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] text-emerald-300">
                          {p.badge}
                        </span>
                      )}
                    </div>
                    <p className="mt-1 text-[11px] text-slate-400">{p.tagline}</p>
                  </button>
                );
              })}
            </div>

            <CredentialForm
              key={selectedAI}
              allowedProviders={[selectedAI]}
              defaultProvider={selectedAI}
              hideProviderSelect
              submitVariant={setup.hasAIProvider ? "secondary" : "primary"}
              submitLabel={
                setup.hasAIProvider ? "Update API Key" : "Save & Continue"
              }
              onSuccess={() => setStep(3)}
            />

            <div className="flex items-center justify-between pt-1">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setStep(1)}
              >
                ← Back
              </Button>
              {setup.hasAIProvider && (
                <Button type="button" size="sm" onClick={() => setStep(3)}>
                  Continue to First Task
                  <ArrowRight className="h-3.5 w-3.5" />
                </Button>
              )}
            </div>
          </>
        )}

        {step === 3 && (
          <div className="space-y-4">
            <div>
              <h2 className="text-base font-semibold text-white">
                Launch Your First Task
              </h2>
              <p className="mt-0.5 text-xs text-slate-400">
                Pick one of your discovered repositories, choose a starter template or open issue, and watch Zesh build a PR.
              </p>
            </div>

            <TaskComposer
              initialRepo={previewRepos[0]?.full_name ?? ""}
              showTemplates
              submitLabel="Launch First Task"
              onCancel={handleSkip}
              onSuccess={(execID) => navigate(`/executions/${execID}`)}
            />

            <div className="flex items-center justify-between pt-1">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setStep(2)}
              >
                ← Back
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={handleSkip}
                className="text-slate-400 hover:text-white"
              >
                Go to workspace without launching
              </Button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
