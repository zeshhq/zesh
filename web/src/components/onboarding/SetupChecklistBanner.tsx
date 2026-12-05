import { Link } from "react-router-dom";
import { ArrowRight, CheckCircle2, Circle, Sparkles, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useSetupStatus } from "@/hooks/useSetupStatus";

export function SetupChecklistBanner() {
  const setup = useSetupStatus();

  if (!setup.isAdmin || setup.isLoading || setup.isComplete || setup.dismissed) {
    return null;
  }

  const items = [
    { label: "Connect GitHub", done: setup.hasGitHub },
    { label: "Add AI Provider", done: setup.hasAIProvider },
    { label: "Run First Task", done: setup.hasFirstTask },
  ];

  return (
    <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/5 p-4">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <div className="flex items-center gap-2 text-xs font-mono uppercase tracking-wider text-emerald-400">
            <Sparkles className="h-3.5 w-3.5" />
            Workspace Setup ({setup.completedCount}/3)
          </div>
          <p className="text-sm text-slate-200">
            Finish connecting GitHub and an AI model so Zesh can execute tasks and open draft PRs.
          </p>
          <div className="flex flex-wrap items-center gap-4 pt-1 text-xs">
            {items.map((item) => (
              <span
                key={item.label}
                className={
                  item.done
                    ? "inline-flex items-center gap-1.5 text-emerald-300"
                    : "inline-flex items-center gap-1.5 text-slate-400"
                }
              >
                {item.done ? (
                  <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400" />
                ) : (
                  <Circle className="h-3.5 w-3.5 text-slate-600" />
                )}
                {item.label}
              </span>
            ))}
          </div>
        </div>

        <div className="flex items-center gap-2">
          <Link to="/onboarding">
            <Button size="sm">
              Continue Setup
              <ArrowRight className="h-3.5 w-3.5" />
            </Button>
          </Link>
          <button
            type="button"
            aria-label="Dismiss setup checklist"
            onClick={setup.dismiss}
            className="cursor-pointer rounded-md p-1.5 text-slate-400 transition-colors hover:bg-elevated hover:text-slate-200"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>
    </div>
  );
}
