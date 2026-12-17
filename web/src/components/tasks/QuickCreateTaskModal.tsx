import { useEffect } from "react";
import { useNavigate } from "react-router-dom";
import { X } from "lucide-react";
import { TaskComposer } from "./TaskComposer";

interface QuickCreateTaskModalProps {
  open: boolean;
  onClose: () => void;
}

export function QuickCreateTaskModal({ open, onClose }: QuickCreateTaskModalProps) {
  const navigate = useNavigate();

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/70 px-4 py-12 backdrop-blur-xs"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="quick-create-title"
        className="w-full max-w-2xl rounded-2xl border border-border-subtle bg-surface shadow-2xl"
      >
        <div className="flex items-center justify-between border-b border-border-subtle px-5 py-3.5">
          <div>
            <h2 id="quick-create-title" className="text-sm font-semibold text-white">
              New Engineering Task
            </h2>
            <p className="text-xs text-slate-400">
              Pick a repository, describe the goal, and Zesh will open a pull request.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close modal"
            className="cursor-pointer rounded-md p-1.5 text-slate-400 transition-colors hover:bg-elevated hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="p-5">
          <TaskComposer
            onCancel={onClose}
            onSuccess={(execID) => {
              onClose();
              navigate(`/executions/${execID}`);
            }}
          />
        </div>
      </div>
    </div>
  );
}
