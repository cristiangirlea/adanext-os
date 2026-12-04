import type { BridgeResult } from "../../ui/src/client/api";
import { createDispatcher, desktopMethods, type Caller } from "../../client-node/src/dispatcher";
import type { EventStream, StreamOptions } from "../../client-node/src/sse";

// The typed bridge between the renderer and adad. Every call is checked to come from the Ada
// page's top frame, then handed to the shared dispatcher (client-node) with its window as the
// caller, which checks the arguments' shape and forwards it as the matching /v1 request; adad's
// refusal comes back as adad's code. The bridge decides no permission of its own (decisions log,
// 2026-10-14, #5).

// The subset of Electron's WebFrameMain, WebContents and IpcMainInvokeEvent the bridge reads;
// tests pass plain objects of the same shape.
export interface FrameLike {
  url: string;
  parent: unknown;
}
export interface NavigationLike {
  isMainFrame: boolean;
  isSameDocument: boolean;
}
export interface SenderLike {
  id: number;
  send(channel: string, ...args: unknown[]): void;
  on(event: "did-start-navigation", listener: (details: NavigationLike) => void): unknown;
  on(event: "render-process-gone", listener: () => void): unknown;
  once(event: "destroyed", listener: () => void): unknown;
  isDestroyed(): boolean;
}
export interface BridgeEvent {
  senderFrame: FrameLike | null;
  sender: SenderLike;
}

export interface BridgeOptions {
  // The pipe or socket adad listens on; undefined when the shell was not told one.
  socketPath: string | undefined;
  // The Ada page's URL; only its top frame may call.
  pageUrl: string;
  // The channel events are pushed on. The preload listens on it.
  eventChannel?: string;
  openStream?: (options: StreamOptions) => EventStream;
  finishQuit?: () => Promise<void>;
  // Opens the native folder dialog for the calling window: the chosen path, or null. A path
  // enters only this way (decisions log, 2026-10-20).
  chooseFolder?: (event: BridgeEvent, title: string) => Promise<string | null>;
  // Opens the native file dialogs for the listener's certificate and key: their paths, or null
  // when the owner cancelled one. The paths go to adad and never to the renderer.
  chooseCertificate?: (event: BridgeEvent) => Promise<{ certificate: string; key: string } | null>;
  // Opens the native file dialog for the DNS token: its path, or null when cancelled. Like the
  // certificate's, the path goes to adad and never to the renderer.
  chooseDnsToken?: (event: BridgeEvent) => Promise<string | null>;
  now?: () => number;
}

export interface Bridge {
  handle(event: BridgeEvent, method: unknown, args: unknown): Promise<BridgeResult<unknown>>;
  close(): void;
}

function refused(code: string, message: string): BridgeResult<never> {
  return { ok: false, error: { code, status: 0, message } };
}

function sameTopFrame(frame: FrameLike | null, pageUrl: string): boolean {
  if (frame === null || frame.parent !== null || typeof frame.url !== "string") return false;
  try {
    const url = new URL(frame.url);
    url.hash = "";
    return url.href === pageUrl;
  } catch {
    return false;
  }
}

// A window as the dispatcher's caller; the event is kept for the native dialogs.
interface Window extends Caller {
  event: BridgeEvent;
}

export function createBridge(options: BridgeOptions): Bridge {
  const channel = options.eventChannel ?? "ada:event";
  const dispatcher = createDispatcher<Window>({
    socketPath: options.socketPath,
    allow: desktopMethods,
    openStream: options.openStream,
    finishQuit: options.finishQuit,
    chooseFolder: options.chooseFolder && ((w, title) => options.chooseFolder!(w.event, title)),
    chooseCertificate: options.chooseCertificate && ((w) => options.chooseCertificate!(w.event)),
    chooseDnsToken: options.chooseDnsToken && ((w) => options.chooseDnsToken!(w.event)),
    now: options.now,
  });
  const watched = new Set<number>();
  let closed = false;

  // A subscription belongs to the document that opened it. The streams of a sender close when
  // its top-frame document is replaced (a reload recreates the preload, which starts its ids
  // over), when its renderer process is gone, and when the WebContents is destroyed.
  const watch = (sender: SenderLike): void => {
    if (watched.has(sender.id)) return;
    watched.add(sender.id);
    const id = String(sender.id);
    sender.on("did-start-navigation", (details) => {
      if (details.isMainFrame && !details.isSameDocument) dispatcher.drop(id);
    });
    sender.on("render-process-gone", () => dispatcher.drop(id));
    sender.once("destroyed", () => {
      dispatcher.drop(id);
      watched.delete(sender.id);
    });
  };

  return {
    async handle(event, method, args) {
      if (closed) return refused("internal", "the bridge is closed");
      if (!sameTopFrame(event.senderFrame, options.pageUrl)) return refused("unexpected_sender", "the call did not come from the Ada page's top frame");
      const sender = event.sender;
      const window: Window = {
        id: String(sender.id),
        event,
        push: (subId, message) => sender.send(channel, subId, message),
        alive: () => !sender.isDestroyed(),
      };
      // Watched before the stream opens, so a window gone meanwhile still drops it.
      if (method === "subscribe") watch(sender);
      return dispatcher.handle(window, method, args);
    },
    close() {
      closed = true;
      dispatcher.close();
    },
  };
}
