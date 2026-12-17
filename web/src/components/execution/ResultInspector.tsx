import { useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import {
  Ban,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  FileCode2,
  GitPullRequest,
  ShieldAlert,
} from "lucide-react";
import type {
  ArtifactDTO,
  ExecutionDTO,
  ExecutionStepDTO,
} from "@/api/types";
import { StatusBadge } from "@/components/ui/status-badge";

const STEP_LABELS: Record<string, string> = {
  create_box: "Create Sandbox",
  checkout_code: "Checkout Code",
  run_agent: "Run Coding Agent",
  verify_changes: "Verify Changes",
  create_pull_request: "Create Pull Request",
  cleanup: "Cleanup Sandbox",
};

function isCancellationError(msg?: string): boolean {
  if (!msg) return false;
  const lower = msg.toLowerCase();
  return lower.includes("context canceled") || lower.includes("execution interrupted");
}

function renderInlineMarkdown(text: string): ReactNode[] {
  const tokens = text.split(/(`[^`]+`|\*\*[^*]+\*\*)/g);
  return tokens.map((tok, i) => {
    if (tok.startsWith("`") && tok.endsWith("`") && tok.length > 2) {
      return (
        <code
          key={i}
          className="rounded bg-elevated px-1.5 py-0.5 font-mono text-[12px] text-emerald-300"
        >
          {tok.slice(1, -1)}
        </code>
      );
    }
    if (tok.startsWith("**") && tok.endsWith("**") && tok.length > 4) {
      return (
        <strong key={i} className="font-semibold text-white">
          {tok.slice(2, -2)}
        </strong>
      );
    }
    return tok;
  });
}

function SimpleMarkdown({ content }: { content: string }) {
  const lines = content.split("\n");
  const blocks: ReactNode[] = [];
  let listItems: string[] = [];

  const flushList = (key: string) => {
    if (listItems.length === 0) return;
    blocks.push(
      <ul key={key} className="list-disc space-y-1 pl-5 text-sm text-slate-200">
        {listItems.map((item, idx) => (
          <li key={idx}>{renderInlineMarkdown(item)}</li>
        ))}
      </ul>,
    );
    listItems = [];
  };

  lines.forEach((rawLine, idx) => {
    const line = rawLine.trim();
    if (!line) {
      flushList(`list-${idx}`);
      return;
    }
    if (line.startsWith("### ")) {
      flushList(`list-${idx}`);
      blocks.push(
        <h4
          key={idx}
          className="pt-2 text-xs font-semibold uppercase tracking-wider text-slate-300"
        >
          {line.slice(4)}
        </h4>,
      );
      return;
    }
    if (line.startsWith("## ")) {
      flushList(`list-${idx}`);
      blocks.push(
        <h3 key={idx} className="pt-2 text-sm font-semibold text-white">
          {line.slice(3)}
        </h3>,
      );
      return;
    }
    if (line.startsWith("- ") || line.startsWith("* ")) {
      listItems.push(line.slice(2));
      return;
    }
    flushList(`list-${idx}`);
    blocks.push(
      <p key={idx} className="text-sm leading-relaxed text-slate-200">
        {renderInlineMarkdown(line)}
      </p>,
    );
  });
  flushList("list-end");

  return <div className="space-y-2">{blocks}</div>;
}

function parseFriendlyError(raw: string): {
  summary: string;
  hint?: string;
  linkTo?: string;
  linkLabel?: string;
} {
  const lower = raw.toLowerCase();
  if (
    lower.includes("quota") ||
    lower.includes("429") ||
    lower.includes("resource_exhausted")
  ) {
    return {
      summary: "AI provider rate limit or quota exceeded.",
      hint: "Check your billing/quota or switch to another API key in Settings.",
      linkTo: "/settings",
      linkLabel: "Open Settings",
    };
  }
  if (
    lower.includes("api key") ||
    lower.includes("401") ||
    lower.includes("unauthenticated")
  ) {
    return {
      summary: "Authentication failed with the configured credential.",
      hint: "Verify your GitHub or AI provider API key in Settings.",
      linkTo: "/settings",
      linkLabel: "Update Credentials",
    };
  }
  if (lower.includes("not found") && lower.includes("repo")) {
    return {
      summary:
        "Repository not found or inaccessible with the current GitHub credential.",
      hint: "Ensure the repository is granted access in your GitHub App or PAT.",
      linkTo: "/onboarding",
      linkLabel: "Check GitHub Connection",
    };
  }
  const firstLine = raw.split("\n")[0];
  return {
    summary: firstLine.length > 180 ? `${firstLine.slice(0, 180)}…` : firstLine,
  };
}

export function ResultInspector({
  execution,
  steps,
  artifacts,
}: {
  execution: ExecutionDTO;
  steps: ExecutionStepDTO[];
  artifacts: ArtifactDTO[];
}) {
  const [expandedSteps, setExpandedSteps] = useState<Record<string, boolean>>({});
  const [showRawError, setShowRawError] = useState(false);

  const verifyStep = steps.find((s) => s.step_id === "verify_changes");
  const agentStep = steps.find((s) => s.step_id === "run_agent");
  const prStep = steps.find((s) => s.step_id === "create_pull_request");

  const isCancelled =
    execution.status === "cancelled" ||
    isCancellationError(execution.error_message);

  const finalAnswer =
    execution.result_summary?.final_answer ??
    (typeof agentStep?.output?.final_answer === "string"
      ? agentStep.output.final_answer
      : undefined);

  const prURL =
    execution.pr_url ??
    execution.result_summary?.pr_url ??
    (typeof prStep?.output?.pr_url === "string" ? prStep.output.pr_url : undefined);

  const isDraftPR = prStep?.output?.draft === true;

  const branch =
    execution.result_summary?.branch ??
    (typeof prStep?.output?.branch === "string" ? prStep.output.branch : undefined);

  const verifyOut = verifyStep?.output as
    | {
        command?: string;
        exit_code?: number;
        stdout?: string;
        stderr?: string;
        reason?: string;
      }
    | undefined;

  const friendlyErr =
    !isCancelled && execution.error_message
      ? parseFriendlyError(execution.error_message)
      : null;

  const toggleStep = (stepID: string) =>
    setExpandedSteps((prev) => ({ ...prev, [stepID]: !prev[stepID] }));

  return (
    <div className="space-y-4">
      {isCancelled && (
        <div className="flex items-start gap-3 rounded-xl border border-slate-700 bg-surface p-4 text-sm">
          <Ban className="mt-0.5 h-4 w-4 shrink-0 text-slate-400" />
          <div>
            <div className="font-medium text-slate-100">Execution Cancelled</div>
            <p className="mt-0.5 text-xs text-slate-400">
              This run was stopped before completion and its sandbox was cleaned up. Click{" "}
              <span className="font-medium text-slate-200">Retry</span> above to start a fresh run.
            </p>
          </div>
        </div>
      )}

      {!isCancelled && execution.error_message && friendlyErr && (
        <div className="space-y-2.5 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-sm text-rose-200">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="flex items-start gap-2.5">
              <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
              <div>
                <div className="font-semibold text-rose-200">
                  {friendlyErr.summary}
                </div>
                {friendlyErr.hint && (
                  <p className="mt-0.5 text-xs text-rose-300/80">
                    {friendlyErr.hint}
                  </p>
                )}
              </div>
            </div>
            {friendlyErr.linkTo && friendlyErr.linkLabel && (
              <Link
                to={friendlyErr.linkTo}
                className="inline-flex items-center rounded-md border border-rose-400/30 bg-rose-500/15 px-2.5 py-1 text-xs font-medium text-rose-100 hover:bg-rose-500/25"
              >
                {friendlyErr.linkLabel}
              </Link>
            )}
          </div>

          <button
            type="button"
            onClick={() => setShowRawError((v) => !v)}
            className="inline-flex cursor-pointer items-center gap-1 font-mono text-[11px] text-rose-300/80 hover:text-rose-200"
          >
            {showRawError ? (
              <ChevronDown className="h-3 w-3" />
            ) : (
              <ChevronRight className="h-3 w-3" />
            )}
            {showRawError ? "Hide raw error details" : "Show raw error details"}
          </button>

          {showRawError && (
            <pre className="max-h-56 overflow-auto rounded-lg border border-rose-500/20 bg-canvas p-3 font-mono text-[11px] whitespace-pre-wrap text-rose-200">
              {execution.error_message}
            </pre>
          )}
        </div>
      )}

      {prURL && (
        <div className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-emerald-500/30 bg-emerald-500/5 p-5">
          <div className="space-y-1">
            <div className="inline-flex items-center gap-2 font-mono text-xs uppercase tracking-wider text-emerald-400">
              <GitPullRequest className="h-3.5 w-3.5" />
              Pull Request Delivered
              {isDraftPR && (
                <span className="rounded-full border border-slate-600 bg-elevated px-2 py-0.5 text-[10px] font-medium normal-case text-slate-300">
                  Draft
                </span>
              )}
            </div>
            <div className="text-base font-semibold text-white">
              {execution.result_summary?.pr_number
                ? `PR #${execution.result_summary.pr_number}`
                : "GitHub Pull Request"}
            </div>
            {branch && (
              <p className="text-xs text-slate-300">
                Branch <code className="text-emerald-300">{branch}</code>
              </p>
            )}
          </div>
          <a
            href={prURL}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 transition-colors hover:bg-emerald-400"
          >
            Open PR on GitHub
            <ExternalLink className="h-3.5 w-3.5" />
          </a>
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="space-y-3 rounded-xl border border-border-subtle bg-surface p-5">
          <div className="font-mono text-xs uppercase tracking-wider text-slate-400">
            Agent Summary
          </div>
          {finalAnswer ? (
            <SimpleMarkdown content={finalAnswer} />
          ) : (
            <p className="text-xs text-slate-500">
              {isCancelled
                ? "Agent was stopped before producing a summary."
                : "No final summary recorded yet."}
            </p>
          )}
        </div>

        <div className="space-y-3 rounded-xl border border-border-subtle bg-surface p-5">
          <div className="flex items-center justify-between">
            <span className="font-mono text-xs uppercase tracking-wider text-slate-400">
              Verification Output
            </span>
            {typeof verifyOut?.exit_code === "number" && (
              <span
                className={
                  verifyOut.exit_code === 0
                    ? "rounded bg-emerald-500/15 px-2 py-0.5 font-mono text-[11px] text-emerald-400"
                    : "rounded bg-rose-500/15 px-2 py-0.5 font-mono text-[11px] text-rose-400"
                }
              >
                exit {verifyOut.exit_code}
              </span>
            )}
          </div>
          {verifyOut?.command ? (
            <div className="space-y-2">
              <div className="rounded bg-canvas px-2.5 py-1.5 font-mono text-xs text-amber-200">
                $ {verifyOut.command}
              </div>
              {(verifyOut.stdout || verifyOut.stderr) && (
                <pre className="max-h-56 overflow-auto rounded-lg border border-border-subtle bg-canvas p-3 text-xs text-slate-300">
                  {verifyOut.stdout || verifyOut.stderr}
                </pre>
              )}
            </div>
          ) : isCancelled ? (
            <p className="text-xs text-slate-500">
              Skipped because the execution was cancelled.
            </p>
          ) : verifyOut?.reason?.toLowerCase().includes("no verification command") ? (
            <p className="text-xs leading-relaxed text-slate-400">
              No verification command configured. Set{" "}
              <code className="text-slate-300">workflow.verify_command</code> in{" "}
              <code className="text-slate-300">zesh.yaml</code> to run automated tests before opening PRs.
            </p>
          ) : (
            <p className="text-xs text-slate-500">
              {verifyStep?.status === "skipped"
                ? "Skipped because an earlier stage did not complete."
                : "Verification has not run yet."}
            </p>
          )}
        </div>
      </div>

      {/* Collapsible Step Checkpoints */}
      <div className="overflow-hidden rounded-xl border border-border-subtle bg-surface">
        <div className="border-b border-border-subtle bg-elevated/60 px-4 py-2.5 font-mono text-xs text-slate-300">
          Step Checkpoints ({steps.length})
        </div>
        <div className="divide-y divide-border-subtle">
          {steps.map((step) => {
            const stepCancelled =
              step.status === "cancelled" ||
              (step.status === "failed" && isCancellationError(step.error_message));
            const displayStatus = stepCancelled ? "cancelled" : step.status;
            const isOpen = Boolean(expandedSteps[step.id]);
            const hasDetails = Boolean(
              step.output || (!stepCancelled && step.error_message),
            );
            return (
              <div key={step.id}>
                <button
                  type="button"
                  disabled={!hasDetails}
                  onClick={() => hasDetails && toggleStep(step.id)}
                  className="flex w-full cursor-pointer items-center justify-between px-4 py-3 text-left text-xs transition-colors hover:bg-elevated/40 disabled:cursor-default"
                >
                  <span className="flex items-center gap-2 font-medium text-slate-200">
                    {hasDetails ? (
                      isOpen ? (
                        <ChevronDown className="h-3.5 w-3.5 text-slate-400" />
                      ) : (
                        <ChevronRight className="h-3.5 w-3.5 text-slate-400" />
                      )
                    ) : (
                      <span className="w-3.5" />
                    )}
                    <span className="font-mono text-slate-500">
                      {step.step_order}.
                    </span>
                    <span>{STEP_LABELS[step.step_id] ?? step.step_id}</span>
                  </span>
                  <StatusBadge status={displayStatus} />
                </button>

                {isOpen && (
                  <div className="space-y-2 border-t border-border-subtle/60 bg-canvas/50 px-4 py-3">
                    {stepCancelled ? (
                      <div className="text-xs text-slate-400">
                        Stopped when the execution was cancelled.
                      </div>
                    ) : (
                      step.error_message && (
                        <div className="font-mono text-xs text-rose-400">
                          {step.error_message}
                        </div>
                      )
                    )}
                    {step.output && (
                      <pre className="max-h-56 overflow-auto rounded-lg border border-border-subtle bg-canvas p-3 text-[11px] text-slate-300">
                        {JSON.stringify(step.output, null, 2)}
                      </pre>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </div>

      {/* Artifacts */}
      {artifacts.length > 0 && (
        <div className="overflow-hidden rounded-xl border border-border-subtle bg-surface">
          <div className="border-b border-border-subtle bg-elevated/60 px-4 py-2.5 font-mono text-xs text-slate-300">
            Artifacts ({artifacts.length})
          </div>
          <div className="divide-y divide-border-subtle">
            {artifacts.map((art) => (
              <div
                key={art.id}
                className="flex items-center justify-between px-4 py-3 text-xs"
              >
                <div className="flex items-center gap-2.5">
                  <FileCode2 className="h-4 w-4 text-slate-400" />
                  <div>
                    <div className="font-medium text-slate-200">{art.name}</div>
                    <div className="font-mono text-[11px] text-slate-500">
                      {art.type} · {art.path}
                    </div>
                  </div>
                </div>
                <div className="flex items-center gap-3">
                  <span className="font-mono text-slate-400">
                    {(art.size_bytes / 1024).toFixed(1)} KB
                  </span>
                  <a
                    href={`/api/v1/artifacts/${art.id}`}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 rounded border border-border-subtle px-2 py-1 font-mono text-[11px] text-slate-300 transition-colors hover:border-emerald-500/40 hover:text-emerald-300"
                  >
                    Open
                    <ExternalLink className="h-3 w-3" />
                  </a>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
