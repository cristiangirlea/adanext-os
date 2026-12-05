import type { AdaClient } from "../api";
import { createBridgeClient, hasBridge } from "./bridge";
import { createHttpsClient } from "./https";
import { createWebviewClient, hasWebview } from "./webview";

// The editor's webview reaches adad through the extension, the desktop shell through its preload
// bridge; without either the page is in a browser on adad's network listener, which it reaches
// over HTTPS. main.tsx asks here, once.
export function chooseClient(): AdaClient {
  if (hasWebview()) return createWebviewClient();
  if (hasBridge()) return createBridgeClient();
  return createHttpsClient();
}
