import { ExternalLink, FileCode2, GitPullRequest, ShieldAlert } from "lucide-react";
import type {
  ArtifactDTO,
  ExecutionDTO,
  ExecutionStepDTO,
} from "@/api/types";

export function ResultInspector({
  execution,
  steps,
  artifacts,
}: {
  execution: ExecutionDTO;
  steps: ExecutionStepDTO[];
  artifacts: ArtifactDTO[];
}) {
  const verifyStep = steps.find((s) => s.step_id === "verify_changes");
  const agentStep = steps.find((s) => s.step_id === "run_agent");
  const prStep = steps.find((s) => s.step_id === "create_pull_request");

  const finalAnswer =
    execution.result_summary?.final_answer ??
    (typeof agentStep?.output?.final_answer === "string"
      ? agentStep.output.final_answer
      : undefined);

  const prURL =
    execution.pr_url ??
    execution.result_summary?.pr_url ??
    (typeof prStep?.output?.pr_url === "string" ? prStep.output.pr_url : undefined);

  const branch =
    execution.result_summary?.branch ??
    (typeof prStep?.output?.branch === "string" ? prStep.output.branch : undefined);

  const verifyOut = verifyStep?.output as
    | { command?: string; exit_code?: number; stdout?: string; stderr?: string; reason?: string }
    | undefined;

  return (
    <div className="space-y-4">
      {execution.error_message && (
        <div className="flex items-start gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-sm text-rose-200">
          <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
          <div>
            <div className="font-semibold text-rose-300">Execution Error</div>
            <p className="mt-1 font-mono text-xs whitespace-pre-wrap">
              {execution.error_message}
            </p>
          </div>
        </div>
      )}

      {prURL && (
        <div className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-emerald-500/30 bg-emerald-500/5 p-5">
          <div className="space-y-1">
            <div className="inline-flex items-center gap-1.5 font-mono text-xs uppercase tracking-wider text-emerald-400">
              <GitPullRequest className="h-3.5 w-3.5" />
              Pull Request Delivered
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
        <div className="space-y-2 rounded-xl border border-border-subtle bg-surface p-4">
          <div className="font-mono text-xs uppercase tracking-wider text-slate-400">
            Agent Summary
          </div>
          {finalAnswer ? (
            <p className="whitespace-pre-wrap text-sm leading-relaxed text-slate-200">
              {finalAnswer}
            </p>
          ) : (
            <p className="text-xs text-slate-500">
              No final summary recorded yet.
            </p>
          )}
        </div>

        <div className="space-y-2 rounded-xl border border-border-subtle bg-surface p-4">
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
                exit_code: {verifyOut.exit_code}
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
          ) : (
            <p className="text-xs text-slate-500">
              {verifyOut?.reason ??
                (verifyStep?.status === "skipped"
                  ? "Verification step skipped."
                  : "Verification has not run yet.")}
            </p>
          )}
        </div>
      </div>

      {/* Step Details */}
      <div className="overflow-hidden rounded-xl border border-border-subtle bg-surface">
        <div className="border-b border-border-subtle bg-elevated/60 px-4 py-2.5 font-mono text-xs text-slate-300">
          Step Checkpoints ({steps.length})
        </div>
        <div className="divide-y divide-border-subtle">
          {steps.map((step) => (
            <div key={step.id} className="space-y-2 p-4">
              <div className="flex items-center justify-between font-mono text-xs">
                <span className="font-medium text-slate-200">
                  {step.step_order}. {step.step_id}
                </span>
                <span className="text-slate-400">{step.status}</span>
              </div>
              {step.output && (
                <pre className="max-h-40 overflow-auto rounded border border-border-subtle bg-canvas p-2.5 text-[11px] text-slate-300">
                  {JSON.stringify(step.output, null, 2)}
                </pre>
              )}
              {step.error_message && (
                <div className="font-mono text-xs text-rose-400">
                  {step.error_message}
                </div>
              )}
            </div>
          ))}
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
