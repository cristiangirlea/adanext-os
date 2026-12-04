// The built UI's page as the webview serves it. The page has no network: its policy has no
// connect-src, so it reaches adad only through the extension's postMessage. Scripts run under a
// per-page nonce; styles, fonts and images come from the webview's own resource origin, which
// localResourceRoots narrows to the bundled UI.

// Host sources and 'self', as VS Code gives them; no other keyword and no ';'.
const source = /^(?:'self'|[A-Za-z0-9.:/*+-]+)(?: (?:'self'|[A-Za-z0-9.:/*+-]+))*$/;
const nonces = /^[A-Za-z0-9+/]{16,}={0,2}$/;

export function policy(cspSource: string, nonce: string): string {
  if (!source.test(cspSource)) throw new Error(`the webview's resource source cannot go in a policy: ${cspSource}`);
  if (!nonces.test(nonce)) throw new Error("the nonce is not base64");
  return [
    "default-src 'none'",
    `script-src 'nonce-${nonce}'`,
    `style-src ${cspSource}`,
    `font-src ${cspSource}`,
    `img-src ${cspSource} data:`,
    `base-uri ${cspSource}`,
    "form-action 'none'",
    "object-src 'none'",
  ].join("; ");
}

export interface PageOptions {
  // The bundle's webview URI, ending in "/": the page's relative URLs resolve against it.
  base: string;
  cspSource: string;
  nonce: string;
  // A script the test host runs before the page's own; never given outside the test host.
  probe?: string;
}

export function pageHtml(index: string, options: PageOptions): string {
  const csp = policy(options.cspSource, options.nonce);
  if (/["<>\s]/.test(options.base)) throw new Error("the base URI cannot go in an attribute");
  if (options.probe !== undefined && /<\/script/i.test(options.probe)) throw new Error("the probe would end its script element");

  // The built page's comments describe the browser's policy; the webview's is its own.
  let html = index.replace(/<!--[\s\S]*?-->/g, "");
  const meta = /<meta\s+http-equiv="Content-Security-Policy"\s+content="[^"]*"\s*\/?>/g;
  if ((html.match(meta) ?? []).length !== 1) throw new Error("the built page does not carry exactly one policy");
  // Replacements are functions: a string would read "$&" and the like in them as patterns.
  html = html.replace(meta, () => `<meta http-equiv="Content-Security-Policy" content="${csp}" />`);

  const charset = '<meta charset="utf-8" />';
  if (html.split(charset).length !== 2) throw new Error("the built page does not start with its charset");
  const scripts = html.match(/<script\b/g) ?? [];
  if (scripts.length < 2) throw new Error("the built page lacks its theme script or module");
  html = html.replace(/<script\b/g, () => `<script nonce="${options.nonce}"`);
  const probe = options.probe === undefined ? "" : `\n    <script nonce="${options.nonce}">${options.probe}</script>`;
  return html.replace(charset, () => `${charset}\n    <base href="${options.base}">${probe}`);
}
