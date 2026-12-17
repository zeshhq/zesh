import { useEffect, useRef, useState } from "react";
import type {
  AgentFeedItem,
  ExecutionDTO,
  ExecutionStatus,
  ExecutionStepDTO,
  SSEEventPayload,
} from "@/api/types";

export const TERMINAL_STATUSES = new Set<ExecutionStatus>([
  "completed",
  "failed",
  "cancelled",
]);

export function isTerminalStatus(status?: string): boolean {
  return Boolean(status && TERMINAL_STATUSES.has(status as ExecutionStatus));
}

export interface LiveExecutionState {
  execution: ExecutionDTO | null;
  steps: ExecutionStepDTO[];
  feed: AgentFeedItem[];
  connected: boolean;
  streamError: string | null;
}

const KNOWN_SSE_EVENTS = [
  "execution.snapshot",
  "execution.started",
  "execution.completed",
  "execution.failed",
  "execution.cancelled",
  "step.started",
  "step.completed",
  "step.failed",
  "step.cancelled",
  "step.skipped",
  "agent.thought",
  "agent.tool_call",
  "agent.tool_result",
  "agent.completed",
  "agent.failed",
] as const;

interface PersistedToolCall {
  name?: string;
  arguments?: string;
  output?: string;
  is_error?: boolean;
}

interface PersistedAgentStep {
  iteration?: number;
  thought?: string;
  tool_calls?: PersistedToolCall[];
}

export function hydrateFeedFromSteps(steps: ExecutionStepDTO[]): AgentFeedItem[] {
  const agentStep = steps.find((s) => s.step_id === "run_agent");
  const rawSteps = agentStep?.output?.steps;
  if (!Array.isArray(rawSteps)) return [];

  const ts = agentStep?.finished_at ?? agentStep?.started_at ?? new Date().toISOString();
  const items: AgentFeedItem[] = [];

  (rawSteps as PersistedAgentStep[]).forEach((st, idx) => {
    const iter = st.iteration ?? idx + 1;
    if (st.thought && st.thought.trim()) {
      items.push({
        id: `persisted-thought-${iter}`,
        type: "agent.thought",
        timestamp: ts,
        iteration: iter,
        thought: st.thought,
      });
    }
    (st.tool_calls ?? []).forEach((tc, tcIdx) => {
      if (tc.name) {
        items.push({
          id: `persisted-call-${iter}-${tcIdx}`,
          type: "agent.tool_call",
          timestamp: ts,
          iteration: iter,
          tool_name: tc.name,
          tool_args: tc.arguments,
        });
      }
      if (tc.output !== undefined) {
        items.push({
          id: `persisted-res-${iter}-${tcIdx}`,
          type: "agent.tool_result",
          timestamp: ts,
          iteration: iter,
          tool_name: tc.name,
          tool_output: tc.output,
          tool_is_error: Boolean(tc.is_error),
        });
      }
    });
  });

  const finalAnswer = agentStep?.output?.final_answer;
  if (typeof finalAnswer === "string" && finalAnswer.trim()) {
    items.push({
      id: "persisted-final",
      type: "agent.completed",
      timestamp: ts,
      final_answer: finalAnswer,
    });
  }

  return items;
}

export function applySSEEvent(
  prev: LiveExecutionState,
  ev: SSEEventPayload,
): LiveExecutionState {
  if (ev.type === "execution.snapshot" && ev.data) {
    const snapExec = (ev.data.execution as ExecutionDTO | undefined) ?? prev.execution;
    const snapSteps = (ev.data.steps as ExecutionStepDTO[] | undefined) ?? prev.steps;
    const hydrated =
      prev.feed.length === 0 && snapSteps.length > 0
        ? hydrateFeedFromSteps(snapSteps)
        : prev.feed;
    return {
      ...prev,
      execution: snapExec,
      steps: snapSteps,
      feed: hydrated,
      connected: snapExec ? !isTerminalStatus(snapExec.status) : prev.connected,
      streamError: null,
    };
  }

  let nextExec = prev.execution;
  let nextSteps = prev.steps;
  let nextFeed = prev.feed;

  if (ev.type === "execution.started" && nextExec) {
    nextExec = {
      ...nextExec,
      status: "running",
      started_at: nextExec.started_at ?? ev.timestamp,
    };
  }

  if (
    ev.type === "execution.completed" ||
    ev.type === "execution.failed" ||
    ev.type === "execution.cancelled"
  ) {
    const status = (ev.status ?? ev.type.split(".")[1]) as ExecutionStatus;
    if (nextExec) {
      const summary = ev.data as ExecutionDTO["result_summary"] | undefined;
      nextExec = {
        ...nextExec,
        status,
        finished_at: ev.timestamp,
        result_summary: summary ?? nextExec.result_summary,
        pr_url: summary?.pr_url ?? nextExec.pr_url,
        error_message:
          status === "cancelled"
            ? undefined
            : (summary?.error ??
                (ev.data?.reason as string | undefined) ??
                nextExec.error_message),
      };
    }
  }

  if (ev.type.startsWith("step.") && ev.step_id) {
    const stepStatus = (ev.status ?? ev.type.split(".")[1]) as ExecutionStatus;
    const exists = nextSteps.some((s) => s.step_id === ev.step_id);
    if (exists) {
      nextSteps = nextSteps.map((s) => {
        if (s.step_id !== ev.step_id) return s;
        return {
          ...s,
          status: stepStatus,
          started_at: ev.type === "step.started" ? ev.timestamp : s.started_at,
          finished_at: ev.type !== "step.started" ? ev.timestamp : s.finished_at,
          output: ev.type !== "step.started" && ev.data ? ev.data : s.output,
          error_message:
            ev.type === "step.failed" && typeof ev.data?.error === "string"
              ? ev.data.error
              : s.error_message,
        };
      });
    } else {
      nextSteps = [
        ...nextSteps,
        {
          id: `${ev.execution_id}-${ev.step_id}`,
          execution_id: ev.execution_id,
          step_order: nextSteps.length + 1,
          step_id: ev.step_id,
          status: stepStatus,
          output: ev.data,
          started_at: ev.timestamp,
          created_at: ev.timestamp,
          updated_at: ev.timestamp,
        },
      ];
    }

    if (nextExec) {
      if (ev.type === "step.started") {
        nextExec = { ...nextExec, current_step: ev.step_id };
      }
      if (
        ev.step_id === "create_box" &&
        ev.type === "step.completed" &&
        typeof ev.data?.sandbox_id === "string"
      ) {
        nextExec = { ...nextExec, sandbox_id: ev.data.sandbox_id };
      }
      if (
        ev.step_id === "checkout_code" &&
        ev.type === "step.completed" &&
        typeof ev.data?.branch === "string"
      ) {
        nextExec = {
          ...nextExec,
          result_summary: {
            ...nextExec.result_summary,
            branch: ev.data.branch,
          },
        };
      }
    }
  }

  if (ev.type.startsWith("agent.")) {
    const d = (ev.data ?? {}) as Record<string, unknown>;
    const errStr = typeof d.error === "string" ? d.error : undefined;
    if (
      ev.type === "agent.failed" &&
      errStr &&
      errStr.toLowerCase().includes("context canceled")
    ) {
      return {
        ...prev,
        execution: nextExec,
        steps: nextSteps,
        feed: nextFeed,
        connected: !isTerminalStatus(nextExec?.status),
      };
    }

    const item: AgentFeedItem = {
      id: ev.id ?? `${ev.type}-${ev.timestamp}-${prev.feed.length}`,
      type: ev.type,
      timestamp: ev.timestamp,
      step_id: ev.step_id,
      iteration: typeof d.iteration === "number" ? d.iteration : undefined,
      thought: typeof d.thought === "string" ? d.thought : undefined,
      tool_name: typeof d.tool_name === "string" ? d.tool_name : undefined,
      tool_args: typeof d.tool_args === "string" ? d.tool_args : undefined,
      tool_output: typeof d.tool_output === "string" ? d.tool_output : undefined,
      tool_is_error: typeof d.tool_is_error === "boolean" ? d.tool_is_error : undefined,
      final_answer: typeof d.final_answer === "string" ? d.final_answer : undefined,
      error: errStr,
    };
    if (!nextFeed.some((existing) => existing.id === item.id)) {
      nextFeed = [...nextFeed, item];
    }
  }

  return {
    ...prev,
    execution: nextExec,
    steps: nextSteps,
    feed: nextFeed,
    connected: !isTerminalStatus(nextExec?.status),
  };
}

export function useExecutionSSE(
  executionId: string | undefined,
  initialExecution: ExecutionDTO | null,
  initialSteps: ExecutionStepDTO[],
  onTerminal?: () => void,
) {
  const [state, setState] = useState<LiveExecutionState>({
    execution: initialExecution,
    steps: initialSteps,
    feed: hydrateFeedFromSteps(initialSteps),
    connected: false,
    streamError: null,
  });

  const onTerminalRef = useRef(onTerminal);
  onTerminalRef.current = onTerminal;

  // Reset all live state immediately when switching to a different execution (e.g. Retry).
  useEffect(() => {
    setState({
      execution: null,
      steps: [],
      feed: [],
      connected: false,
      streamError: null,
    });
  }, [executionId]);

  useEffect(() => {
    if (!initialExecution || (executionId && initialExecution.id !== executionId)) {
      return;
    }
    setState((prev) => ({
      ...prev,
      execution: initialExecution,
      steps: initialSteps.length > 0 ? initialSteps : prev.steps,
      feed:
        prev.feed.length === 0 && initialSteps.length > 0
          ? hydrateFeedFromSteps(initialSteps)
          : prev.feed,
    }));
  }, [executionId, initialExecution, initialSteps]);

  useEffect(() => {
    if (!executionId) return;
    if (
      initialExecution &&
      initialExecution.id === executionId &&
      isTerminalStatus(initialExecution.status)
    ) {
      setState((prev) => ({ ...prev, connected: false }));
      return;
    }

    const source = new EventSource(`/api/v1/executions/${executionId}/events`, {
      withCredentials: true,
    });

    source.onopen = () => {
      setState((prev) => ({ ...prev, connected: true, streamError: null }));
    };

    const handleEvent = (raw: MessageEvent<string>) => {
      try {
        const parsed = JSON.parse(raw.data) as SSEEventPayload;
        if (parsed.execution_id && parsed.execution_id !== executionId) {
          return;
        }
        setState((prev) => applySSEEvent(prev, parsed));
        if (
          parsed.type === "execution.completed" ||
          parsed.type === "execution.failed" ||
          parsed.type === "execution.cancelled"
        ) {
          source.close();
          onTerminalRef.current?.();
        }
      } catch {
        // Ignore malformed keepalive or partial frames.
      }
    };

    for (const evName of KNOWN_SSE_EVENTS) {
      source.addEventListener(evName, handleEvent as EventListener);
    }

    source.onerror = () => {
      setState((prev) => {
        if (prev.execution && isTerminalStatus(prev.execution.status)) {
          source.close();
          return { ...prev, connected: false };
        }
        return {
          ...prev,
          connected: false,
          streamError: "Stream disconnected; reconnecting automatically...",
        };
      });
    };

    return () => {
      source.close();
    };
  }, [executionId, initialExecution?.id, initialExecution?.status]);

  return state;
}
