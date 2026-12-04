import type { Resolution } from "./resolve";

export type Status =
  | { state: "connected"; socket: string }
  | { state: "starting" }
  | { state: "notFound"; reason: string }
  | { state: "failed"; reason: string };

export interface ConnectIO {
  // The user's endpoint, where a running adad answers.
  socket(): Promise<string>;
  running(socket: string): Promise<boolean>;
  binary(): Resolution;
  // Starts the binary and waits until it answers at the socket.
  start(binary: string, socket: string): Promise<void>;
}

// Connects to the user's adad: a running one first, without looking for any binary; else the
// configured binary, started and waited for. It never stops adad.
export async function connect(io: ConnectIO, report: (status: Status) => void): Promise<Status> {
  const done = (status: Status): Status => {
    report(status);
    return status;
  };
  try {
    const socket = await io.socket();
    if (await io.running(socket)) return done({ state: "connected", socket });
    const found = io.binary();
    if (found.kind === "notFound") return done({ state: "notFound", reason: found.reason });
    report({ state: "starting" });
    await io.start(found.binary, socket);
    return done({ state: "connected", socket });
  } catch (error) {
    return done({ state: "failed", reason: error instanceof Error ? error.message : String(error) });
  }
}
