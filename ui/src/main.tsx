import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { Root } from "./browser/Gate";
import { createBridgeClient, hasBridge } from "./client/adapters/bridge";
import { createHttpsClient } from "./client/adapters/https";
import { createWebviewClient, hasWebview } from "./client/adapters/webview";
import { restoreMotion } from "./motion/effects";
import "./styles/index.css";

// The theme is already on <html> (public/theme-boot.js); a saved motion choice goes on <body>.
restoreMotion();

// The editor's webview reaches adad through the extension, the desktop shell through its preload
// bridge; without either this page is in a browser on adad's network listener, which it reaches
// over HTTPS. Only this module chooses.
const root = document.getElementById("root");
if (!root) throw new Error("ui: no #root element");
createRoot(root).render(
  <StrictMode>
    <Root client={hasWebview() ? createWebviewClient() : hasBridge() ? createBridgeClient() : createHttpsClient()} />
  </StrictMode>,
);
