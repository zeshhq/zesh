import { useNavigate } from "react-router-dom";
import { ArrowLeft } from "lucide-react";
import { TaskComposer } from "@/components/tasks/TaskComposer";
import { Button } from "@/components/ui/button";

export function NewTaskPage() {
  const navigate = useNavigate();

  return (
    <div className="mx-auto max-w-3xl space-y-5 px-4 py-6 sm:px-6 sm:py-7">
      <div className="space-y-3">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => navigate("/tasks")}
          className="-ml-2 text-slate-400 hover:text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          Back to Tasks
        </Button>
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-white">
            New Engineering Task
          </h1>
          <p className="mt-1 text-sm text-slate-400">
            Select a repository and describe what you want built. Zesh runs in an isolated sandbox and opens a draft PR for review.
          </p>
        </div>
      </div>

      <div className="rounded-xl border border-border-subtle bg-surface p-5 sm:p-6">
        <TaskComposer
          showTemplates
          onCancel={() => navigate("/tasks")}
          onSuccess={(execID) => navigate(`/executions/${execID}`)}
        />
      </div>
    </div>
  );
}
