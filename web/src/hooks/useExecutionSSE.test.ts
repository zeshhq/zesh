import { describe, expect, it } from "vitest";
import {
  applySSEEvent,
  hydrateFeedFromSteps,
  type LiveExecutionState,
} from "./useExecutionSSE";

const baseState: LiveExecutionState = {
  execution: {
    id: "exec-1",
    task_id: "task-1",
    workflow_id: "code-to-pr",
    status: "pending",
    created_at: "2026-12-05T10:00:00Z",
    updated_at: "2026-12-05T10:00:00Z",
  },
  steps: [],
  feed: [],
  connected: true,
  streamError: null,
};

describe("applySSEEvent", () => {
  it("hydrates execution and steps from execution.snapshot", () => {
    const next = applySSEEvent(baseState, {
      execution_id: "exec-1",
      type: "execution.snapshot",
      timestamp: "2026-12-05T10:00:01Z",
      data: {
        execution: { ...baseState.execution!, status: "running" },
        steps: [
          {
            id: "s1",
            execution_id: "exec-1",
            step_order: 1,
            step_id: "create_box",
            status: "completed",
            created_at: "2026-12-05T10:00:01Z",
            updated_at: "2026-12-05T10:00:01Z",
          },
        ],
      },
    });

    expect(next.execution?.status).toBe("running");
    expect(next.steps).toHaveLength(1);
    expect(next.connected).toBe(true);
  });

  it("appends and deduplicates agent events and updates step state", () => {
    let state = applySSEEvent(baseState, {
      execution_id: "exec-1",
      type: "step.started",
      step_id: "run_agent",
      status: "running",
      timestamp: "2026-12-05T10:00:02Z",
    });

    expect(state.execution?.current_step).toBe("run_agent");
    expect(state.steps[0]?.status).toBe("running");

    const thoughtEv = {
      id: "ev-42",
      execution_id: "exec-1",
      type: "agent.thought",
      step_id: "run_agent",
      timestamp: "2026-12-05T10:00:03Z",
      data: { iteration: 1, thought: "Inspecting repository layout" },
    };

    state = applySSEEvent(state, thoughtEv);
    state = applySSEEvent(state, thoughtEv);
    expect(state.feed).toHaveLength(1);
    expect(state.feed[0]?.thought).toBe("Inspecting repository layout");

    state = applySSEEvent(state, {
      execution_id: "exec-1",
      type: "execution.completed",
      status: "completed",
      timestamp: "2026-12-05T10:00:10Z",
      data: { pr_url: "https://github.com/zeshhq/zesh/pull/10" },
    });

    expect(state.execution?.status).toBe("completed");
    expect(state.execution?.pr_url).toBe("https://github.com/zeshhq/zesh/pull/10");
    expect(state.connected).toBe(false);
  });

  it("populates sandbox_id, suppresses context canceled agent.failed, and hydrates persisted steps", () => {
    let state = applySSEEvent(baseState, {
      execution_id: "exec-1",
      type: "step.completed",
      step_id: "create_box",
      status: "completed",
      timestamp: "2026-12-05T10:00:02Z",
      data: { sandbox_id: "box-abc123" },
    });
    expect(state.execution?.sandbox_id).toBe("box-abc123");

    state = applySSEEvent(state, {
      execution_id: "exec-1",
      type: "agent.failed",
      timestamp: "2026-12-05T10:00:04Z",
      data: { error: 'Post "https://generativelanguage.googleapis.com": context canceled' },
    });
    expect(state.feed).toHaveLength(0);

    const hydrated = hydrateFeedFromSteps([
      {
        id: "s3",
        execution_id: "exec-1",
        step_order: 3,
        step_id: "run_agent",
        status: "completed",
        created_at: "2026-12-05T10:00:02Z",
        updated_at: "2026-12-05T10:00:05Z",
        output: {
          final_answer: "All tests pass.",
          steps: [
            {
              iteration: 1,
              thought: "Checking files",
              tool_calls: [
                { name: "list_dir", arguments: '{"path":"."}', output: "main.go" },
              ],
            },
          ],
        },
      },
    ]);
    expect(hydrated.map((i) => i.type)).toEqual([
      "agent.thought",
      "agent.tool_call",
      "agent.tool_result",
      "agent.completed",
    ]);
  });
});
