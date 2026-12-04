import { app, BrowserWindow, dialog, ipcMain, Menu, webContents } from "electron";
import path from "node:path";
import os from "node:os";
import { pathToFileURL } from "node:url";
import { createBridge } from "./bridge";
import { desktopBinary } from "./binary";
import { bindEndpoint, coordinatorConfig, currentSID, endpoint, findOrStart, waitForExit } from "../../client-node/src/adad";

// The Electron main process: one window loading the React app built in ../ui, a typed bridge to
// adad over its per-user pipe or socket. adad is detached, with no inherited stdio;
// closing all windows only closes this process and its subscriptions.

function socketFromArgs(argv: string[], env: NodeJS.ProcessEnv): string | undefined {
  for (const arg of argv) {
    if (arg.startsWith("--adad-socket=")) return arg.slice("--adad-socket=".length) || undefined;
  }
  return env.ADA_ADAD_SOCKET || undefined;
}

const indexPath = path.join(__dirname, "..", "..", "ui", "dist", "index.html");
const pageUrl = pathToFileURL(indexPath).href;
let bridge: ReturnType<typeof createBridge> | undefined;

function createWindow(): void {
  const window = new BrowserWindow({
    width: 1100,
    height: 720,
    title: "Ada",
    webPreferences: {
      preload: path.join(__dirname, "preload.cjs"),
      contextIsolation: true,
      sandbox: true,
      nodeIntegration: false,
      webSecurity: true,
      allowRunningInsecureContent: false,
    },
  });
  // The page is local and loads nothing remote: no navigation away from it, no new windows.
  window.webContents.setWindowOpenHandler(() => ({ action: "deny" }));
  window.webContents.on("will-navigate", (event) => event.preventDefault());
  void window.loadFile(indexPath);
}

app.on("web-contents-created", (_event, contents) => {
  contents.on("will-attach-webview", (event) => event.preventDefault());
});

void app.whenReady().then(async () => {
  const config = coordinatorConfig(process.env, desktopBinary(process.env, path.dirname(app.getPath("exe"))), os.homedir());
  const suppliedSocket = socketFromArgs(process.argv, process.env);
  const socketPath = suppliedSocket ? bindEndpoint(suppliedSocket, config.stateDir) : endpoint(config, process.platform, process.platform === "win32" ? await currentSID() : undefined);
  bridge = createBridge({ socketPath, pageUrl, chooseFolder: async (event, title) => {
    // The only way a path enters: the owner picks it in the native dialog, which main opens.
    const contents = webContents.fromId(event.sender.id);
    const owner = contents ? BrowserWindow.fromWebContents(contents) : null;
    const options = { title, properties: ["openDirectory" as const, "dontAddToRecent" as const] };
    const result = owner ? await dialog.showOpenDialog(owner, options) : await dialog.showOpenDialog(options);
    return result.canceled ? null : (result.filePaths[0] ?? null);
  }, chooseCertificate: async (event) => {
    // The certificate's paths enter the same way, and go from main to adad only.
    const contents = webContents.fromId(event.sender.id);
    const owner = contents ? BrowserWindow.fromWebContents(contents) : null;
    const pick = async (title: string): Promise<string | null> => {
      const options = {
        title,
        properties: ["openFile" as const, "dontAddToRecent" as const],
        filters: [{ name: "PEM files", extensions: ["pem", "crt", "key"] }, { name: "All files", extensions: ["*"] }],
      };
      const result = owner ? await dialog.showOpenDialog(owner, options) : await dialog.showOpenDialog(options);
      return result.canceled ? null : (result.filePaths[0] ?? null);
    };
    const certificate = await pick("Choose the certificate (PEM)");
    if (certificate === null) return null;
    const key = await pick("Choose the private key (PEM)");
    return key === null ? null : { certificate, key };
  }, chooseDnsToken: async (event) => {
    // The token file's path enters the same way, and goes from main to adad only.
    const contents = webContents.fromId(event.sender.id);
    const owner = contents ? BrowserWindow.fromWebContents(contents) : null;
    const options = {
      title: "Choose the DNS token file",
      properties: ["openFile" as const, "dontAddToRecent" as const],
      filters: [{ name: "Text files", extensions: ["txt", "token"] }, { name: "All files", extensions: ["*"] }],
    };
    const result = owner ? await dialog.showOpenDialog(owner, options) : await dialog.showOpenDialog(options);
    return result.canceled ? null : (result.filePaths[0] ?? null);
  }, finishQuit: async () => {
    const windows = BrowserWindow.getAllWindows();
    for (const window of windows) {
      window.setTitle("Ada - waiting for work to stop");
      window.setProgressBar(2); // Native indeterminate progress while the executor drains.
    }
    try {
      // Executor defaults: five 10s stages plus 5s, then 15s for HTTP shutdown.
      await waitForExit(socketPath);
      await new Promise((resolve) => setTimeout(resolve, 1500));
      app.quit();
    } finally {
      for (const window of windows) if (!window.isDestroyed()) {
        window.setProgressBar(-1);
        window.setTitle("Ada");
      }
    }
  } });
  ipcMain.handle("ada:call", (event, method: unknown, args: unknown) => bridge!.handle(event, method, args));
  // The menu item stops nothing itself: the page shows what a stop would end and asks first.
  Menu.setApplicationMenu(Menu.buildFromTemplate([{ label: "Ada", submenu: [{ label: "Quit Ada and stop work", click: () => {
    const window = BrowserWindow.getFocusedWindow() ?? BrowserWindow.getAllWindows()[0];
    if (window?.isMinimized()) window.restore();
    window?.focus();
    window?.webContents.send("ada:quit-requested");
  } }] }]));
  // Only an app launch starts adad. Existing windows reconnect without restarting
  // it, so another window cannot undo the owner's explicit stop.
  try { if (!suppliedSocket) await findOrStart(config, socketPath); } catch (error) { console.error("ada:", error); }
  createWindow();
  app.on("activate", () => {
    if (BrowserWindow.getAllWindows().length === 0) createWindow();
  });
}).catch((error: unknown) => {
  console.error("ada:", error);
  dialog.showErrorBox("Ada could not start", error instanceof Error ? error.message : String(error));
  app.quit();
});

// Closing the window stops nothing: adad runs on its own and keeps the work going. Only
// "Quit Ada and stop work", once the owner confirms the counts, asks adad to stop.
app.on("window-all-closed", () => {
  bridge?.close();
  app.quit();
});
