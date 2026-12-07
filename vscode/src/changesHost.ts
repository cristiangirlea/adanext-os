import * as vscode from "vscode";
import { changesScheme, parseSide, resourcesOf, sideUri, Unreadable, type Contents, type DiffEntry, type Side } from "./changes";

// The diff view's sides in VS Code: a read-only file system on its own scheme, whose files are
// read from Ada's clone through adad. Nothing here reads or writes the user's checkout.

export function uriOf(side: Side): vscode.Uri {
  return vscode.Uri.from({ scheme: changesScheme, ...sideUri(side) });
}

export class ChangesFileSystem implements vscode.FileSystemProvider {
  private readonly changed = new vscode.EventEmitter<vscode.FileChangeEvent[]>();
  readonly onDidChangeFile = this.changed.event;

  constructor(private readonly contents: Contents) {}

  // A side is read at a commit, which never changes: there is nothing to watch.
  watch(): vscode.Disposable {
    return new vscode.Disposable(() => {});
  }

  private async bytes(uri: vscode.Uri): Promise<Uint8Array> {
    const side = parseSide(uri);
    if (!side) throw vscode.FileSystemError.FileNotFound(uri);
    try {
      return await this.contents.read(side);
    } catch (error) {
      if (error instanceof Unreadable && (error.reason === "missing" || error.reason === "not_a_file")) throw vscode.FileSystemError.FileNotFound(uri);
      throw vscode.FileSystemError.Unavailable(error instanceof Error ? error.message : String(error));
    }
  }

  async stat(uri: vscode.Uri): Promise<vscode.FileStat> {
    const bytes = await this.bytes(uri);
    return { type: vscode.FileType.File, ctime: 0, mtime: 0, size: bytes.length, permissions: vscode.FilePermission.Readonly };
  }

  readFile(uri: vscode.Uri): Promise<Uint8Array> {
    return this.bytes(uri);
  }

  readDirectory(uri: vscode.Uri): never {
    throw vscode.FileSystemError.FileNotADirectory(uri);
  }

  createDirectory(uri: vscode.Uri): never {
    throw vscode.FileSystemError.NoPermissions(uri);
  }

  writeFile(uri: vscode.Uri): never {
    throw vscode.FileSystemError.NoPermissions(uri);
  }

  delete(uri: vscode.Uri): never {
    throw vscode.FileSystemError.NoPermissions(uri);
  }

  rename(uri: vscode.Uri): never {
    throw vscode.FileSystemError.NoPermissions(uri);
  }
}

export function withProgress<T>(title: string, work: () => Promise<T>): Promise<T> {
  return Promise.resolve(vscode.window.withProgress({ location: vscode.ProgressLocation.Notification, title }, work));
}

export function registerChanges(contents: Contents): vscode.Disposable {
  return vscode.workspace.registerFileSystemProvider(changesScheme, new ChangesFileSystem(contents), { isReadonly: true, isCaseSensitive: true });
}

// Opens the entries in VS Code's multi-file diff view, one entry per file.
export async function openChanges(title: string, entries: DiffEntry[]): Promise<void> {
  await vscode.commands.executeCommand("vscode.changes", title, resourcesOf(entries).map((sides) => sides.map(uriOf)));
}
