// The test host's probe, run in the panel's page before the page's own scripts (only through the
// extension's test view). It takes the webview's API first and hands it to the page, noting the
// name the page gives itself. It reports policy violations, the theme, the fonts and whether the app
// rendered, and relays calls the host asks for through the page's own channel, so they cross the
// webview as the page's do.
// It also opens a task through the page's own command palette, as the user would.
export const probeSource = String.raw`(function () {
  var host = acquireVsCodeApi();
  var page;
  globalThis.acquireVsCodeApi = function () {
    return { postMessage: function (m) { if (m && m.type === "loaded") page = m.page; host.postMessage(m); } };
  };
  var violations = [];
  document.addEventListener("securitypolicyviolation", function (e) {
    violations.push(e.violatedDirective + " " + e.blockedURI);
  });
  var next = 1000000000;
  var waiting = {};
  window.addEventListener("message", function (e) {
    var d = e.data;
    if (!d || typeof d !== "object") return;
    if (d.type === "probe-call") {
      var id = ++next;
      waiting[id] = d.ref;
      host.postMessage({ type: "call", id: id, method: d.method, args: d.args });
    } else if (d.type === "result" && waiting[d.id] !== undefined) {
      var ref = waiting[d.id];
      delete waiting[d.id];
      host.postMessage({ type: "probe", kind: "result", ref: ref, result: d.result, named: page !== undefined && d.page === page });
    } else if (d.type === "event" && typeof d.subId === "string" && d.subId.indexOf("probe-") === 0) {
      host.postMessage({ type: "probe", kind: "event", subId: d.subId, message: d.message });
    } else if (d.type === "probe-open") {
      // The palette reads the task list when it opens; its option for the task opens it.
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "p", ctrlKey: true, bubbles: true, cancelable: true }));
      var tries = 0;
      var look = function () {
        var options = Array.prototype.filter.call(document.querySelectorAll(".palette-option"), function (o) {
          var label = o.querySelector(".palette-label");
          return label !== null && label.textContent === d.text;
        });
        if (options.length === 1) {
          options[0].click();
          host.postMessage({ type: "probe", kind: "opened", ref: d.ref, found: 1 });
        } else if (++tries < 100) {
          setTimeout(look, 100);
        } else {
          host.postMessage({ type: "probe", kind: "opened", ref: d.ref, found: options.length });
        }
      };
      look();
    } else if (d.type === "probe-state") {
      Promise.all([document.fonts.load('16px "Source Sans 3"'), document.fonts.load('16px "JetBrains Mono"')]).then(function (faces) {
        host.postMessage({ type: "probe", kind: "state", ref: d.ref, theme: document.documentElement.getAttribute("data-theme"), rendered: document.querySelector(".ada") !== null, fonts: [faces[0].length, faces[1].length], violations: violations.slice() });
      }, function (error) {
        host.postMessage({ type: "probe", kind: "state", ref: d.ref, error: String(error), violations: violations.slice() });
      });
    }
  });
  host.postMessage({ type: "probe", kind: "loaded" });
})();`;
