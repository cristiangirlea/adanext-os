import type { BridgeResult, StreamMessage, Task } from "../../ui/src/client/api";

// The status bar's task: the one the user last started or opened in this window. Each event of
// its attempt's stream, and each reconnection, reads the task again from adad; a burst of events
// costs one more read, never one per event. While the task is active it is also read every
// followPollMs: its last change (an attempt's end recorded as verifying) may follow its last event.

export const followPollMs = 5_000;

const retryableStatuses = new Set([408, 429, 500, 502, 503, 504]);

function retryable(error: { code: string; status: number }): boolean {
  return (error.status === 0 && error.code === "coordinator_unreachable") || retryableStatuses.has(error.status);
}

function active(task: Task): boolean {
  return ["preparing", "running", "verifying", "cancel_requested"].includes(task.state) || task.attempt?.state === "pending";
}

export interface TaskStatus {
  text: string;
  tooltip: string;
}

export function taskStatus(task: Task): TaskStatus {
  const pending = task.attempt?.state === "pending" ? task.attempt : undefined;
  // A pending attempt waits for its actor's decision, or for a place in the queue.
  const words =
    pending?.decision?.required && !pending.decision.allowed && !pending.decision.denied
      ? "waiting for a decision"
      : pending?.queue_position !== undefined
        ? `queued (${pending.queue_position})`
        : task.state.replace(/_/g, " ");
  const objective = task.objective.length > 80 ? `${task.objective.slice(0, 79)}…` : task.objective;
  return { text: `$(tasklist) Ada: ${words}`, tooltip: `${objective}: ${words}. Click to open Ada.` };
}

export interface Follower {
  follow(taskId: string): Promise<void>;
  // Reads the followed task again, if any.
  refresh(): Promise<void>;
  // The task followed now, if any.
  followed(): string | undefined;
  dispose(): void;
}

export function createFollower(deps: {
  call: (method: string, args: unknown[]) => Promise<BridgeResult<unknown>>;
  // Opens the attempt's event stream; the answer closes it.
  subscribe: (attemptId: string, push: (message: StreamMessage) => void) => () => void;
  show: (status: TaskStatus) => void;
}): Follower {
  let current: { taskId: string; attempt?: string; close?: () => void; reading?: Promise<void>; again: boolean; retriedOpaque: boolean; timer?: ReturnType<typeof setTimeout> } | undefined;

  const stop = () => {
    current?.close?.();
    clearTimeout(current?.timer);
    current = undefined;
  };

  const read = async (following: NonNullable<typeof current>): Promise<void> => {
    // The pending poll is replaced by this read. Only its answer can schedule the next one.
    clearTimeout(following.timer);
    following.timer = undefined;
    const result = await deps.call("getTask", [following.taskId]);
    if (current !== following) return;
    if (!result.ok) {
      deps.show({ text: "$(tasklist) Ada: task unavailable", tooltip: `${result.error.message}. Click to open Ada.` });
      // The dispatcher shares these two codes between transient (deadline, truncated reply)
      // and permanent (failed endpoint proof, invalid JSON) errors. Try once, not forever.
      const opaque = result.error.status === 0 && ["internal", "bad_response"].includes(result.error.code);
      if (!opaque) following.retriedOpaque = false;
      if (retryable(result.error) || (opaque && !following.retriedOpaque)) {
        following.timer = setTimeout(() => {
          if (opaque) following.retriedOpaque = true;
          void refresh(following);
        }, followPollMs);
      }
      return;
    }
    following.retriedOpaque = false;
    const task = result.value as Task;
    deps.show(taskStatus(task));
    following.timer = active(task) ? setTimeout(() => void refresh(following), followPollMs) : undefined;
    const attempt = task.attempt?.id;
    if (attempt && attempt !== following.attempt) {
      following.close?.();
      following.attempt = attempt;
      following.close = deps.subscribe(attempt, (message) => {
        if (message.type === "event" || (message.type === "status" && message.status === "connected")) void refresh(following);
      });
    }
  };

  const refresh = (following: NonNullable<typeof current>): Promise<void> => {
    if (current !== following) return Promise.resolve();
    if (following.reading) {
      following.again = true;
      return following.reading;
    }
    following.reading = (async () => {
      do {
        following.again = false;
        await read(following);
      } while (following.again && current === following);
      following.reading = undefined;
    })();
    return following.reading;
  };

  return {
    async follow(taskId) {
      stop();
      const following = { taskId, again: false, retriedOpaque: false };
      current = following;
      await refresh(following);
    },
    refresh: () => (current ? refresh(current) : Promise.resolve()),
    followed: () => current?.taskId,
    dispose: stop,
  };
}
