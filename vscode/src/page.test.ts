import { describe, expect, it } from "vitest";
import { pageHtml, policy } from "./page";

// The built UI's page as the webview serves it: the built-in policy replaced by the editor's,
// every script under the nonce, a base at the bundle's webview URI, nothing else changed.

const built = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <!--
      a comment about the browser's policy
    -->
    <meta
      http-equiv="Content-Security-Policy"
      content="default-src 'none'; script-src 'self'; connect-src 'self'"
    />
    <title>Ada</title>
    <script src="./theme-boot.js"></script>
    <script type="module" crossorigin src="./assets/index-abc.js"></script>
    <link rel="stylesheet" crossorigin href="./assets/index-abc.css">
  </head>
  <body>
    <div id="root"></div>
  </body>
</html>
`;
// As VS Code 1.146 gives it.
const source = "'self' https://*.vscode-cdn.net";
const base = "https://file+.vscode-resource.vscode-cdn.net/x/dist/ui/";
const nonce = "bm9uY2Vub25jZW5vbmNlbm9u";

function metaPolicies(html: string): string[] {
  return [...html.matchAll(/http-equiv="Content-Security-Policy"\s+content="([^"]*)"/g)].map((m) => m[1]!);
}

describe("the webview's page", () => {
  it("has the editor's policy: nothing by default, scripts by nonce, no network", () => {
    const p = policy(source, nonce);
    expect(p).toBe(`default-src 'none'; script-src 'nonce-${nonce}'; style-src ${source}; font-src ${source}; img-src ${source} data:; base-uri ${source}; form-action 'none'; object-src 'none'`);
    expect(p).not.toContain("connect-src");
    expect(p).not.toContain("unsafe");
  });

  it("replaces the built policy, puts every script under the nonce and the base first", () => {
    const html = pageHtml(built, { base, cspSource: source, nonce });
    expect(metaPolicies(html)).toEqual([policy(source, nonce)]);
    expect(html).not.toContain("connect-src");
    const scripts = [...html.matchAll(/<script\b[^>]*>/g)].map((m) => m[0]);
    expect(scripts).toHaveLength(2);
    for (const tag of scripts) expect(tag).toContain(` nonce="${nonce}"`);
    expect(html.indexOf(`<base href="${base}">`)).toBeGreaterThan(html.indexOf("<meta charset"));
    expect(html.indexOf(`<base href="${base}">`)).toBeLessThan(html.indexOf("<script"));
    expect(html).toContain('src="./assets/index-abc.js"');
    expect(html).toContain('href="./assets/index-abc.css"');
    expect(html).not.toContain("<!--");
  });

  it("puts a test probe, when given, before every other script and under the nonce", () => {
    const html = pageHtml(built, { base, cspSource: source, nonce, probe: "window.probed = 1;" });
    const scripts = [...html.matchAll(/<script\b[^>]*>/g)];
    expect(scripts).toHaveLength(3);
    expect(html.slice(scripts[0]!.index!)).toMatch(new RegExp(`^<script nonce="${nonce}">window\.probed = 1;</script>`));
    expect(() => pageHtml(built, { base, cspSource: source, nonce, probe: "</script><script>" })).toThrow();
  });

  it("copies a probe holding replacement patterns as it is", () => {
    const probe = "var a = '$&' + \"$'\" + '$`';";
    expect(pageHtml(built, { base, cspSource: source, nonce, probe })).toContain(`<script nonce="${nonce}">${probe}</script>`);
  });

  it("refuses a page it cannot rewrite, and values that would break out of the policy or an attribute", () => {
    expect(() => pageHtml(built.replace(/<meta\s+http-equiv[\s\S]*?\/>/, ""), { base, cspSource: source, nonce })).toThrow(/policy/);
    expect(() => pageHtml(built.replace('<meta charset="utf-8" />', ""), { base, cspSource: source, nonce })).toThrow(/charset/);
    expect(() => pageHtml(built, { base, cspSource: "https://a; script-src *", nonce })).toThrow();
    expect(() => pageHtml(built, { base, cspSource: "'unsafe-inline'", nonce })).toThrow();
    expect(() => pageHtml(built, { base, cspSource: "'self' 'unsafe-eval'", nonce })).toThrow();
    expect(() => pageHtml(built, { base: 'https://a/"><script>', cspSource: source, nonce })).toThrow();
    expect(() => pageHtml(built, { base, cspSource: source, nonce: "a'b" })).toThrow();
  });
});
