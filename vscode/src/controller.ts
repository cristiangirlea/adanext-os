import type { Status } from "./connect";

export const statusTexts: Record<Status["state"], string> = {
  connected: "$(check) Ada: connected",
  starting: "$(sync~spin) Ada: starting adad",
  notFound: "$(warning) Ada: adad not found",
  failed: "$(error) Ada: adad failed to start",
};

// The extension's connection state without VS Code: one attempt at a time, another after it when
// the user's setting changed meanwhile, none while connected unless asked.
export interface Controller {
  run(): Promise<Status>;
  settingChanged(): void;
  status(): Status;
}

export function createController(attempt: (report: (status: Status) => void) => Promise<Status>, show: (status: Status) => void): Controller {
  let status: Status = { state: "starting" };
  let current: Promise<Status> | undefined;
  let again = false;
  const report = (next: Status) => {
    status = next;
    show(next);
  };
  const run = (): Promise<Status> => {
    current ??= attempt(report).finally(() => {
      current = undefined;
      if (again) {
        again = false;
        if (status.state !== "connected") void run();
      }
    });
    return current;
  };
  return {
    run,
    settingChanged() {
      if (current) again = true;
      else if (status.state !== "connected") void run();
    },
    status: () => status,
  };
}

// The binary setting's user value only: a workspace or workspace-folder value never counts.
export function userValue<T>(inspected: { globalValue?: T; workspaceValue?: T; workspaceFolderValue?: T } | undefined): T | undefined {
  return inspected?.globalValue;
}
