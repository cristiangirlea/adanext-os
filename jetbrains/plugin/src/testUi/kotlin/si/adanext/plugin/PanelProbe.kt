package si.adanext.plugin

// Runs in the panel's page before the page's own scripts, only through the plugin's test mode. It
// reports what the page is like, relays calls through the page's own channel, and tries the ways
// out of the page. Its call ids start far above the page's, and again at each load.
internal val probeSource = """(function () {
  function post(message, refused) {
    adanextQuery({ request: JSON.stringify(message), persistent: false, onSuccess: function () {}, onFailure: refused || function () {} });
  }
  var violations = [];
  document.addEventListener("securitypolicyviolation", function (e) { violations.push(e.violatedDirective + " " + e.blockedURI); });
  var next = 1000000000;
  // Which load of the page this is.
  var page = String(performance.timeOrigin);
  var waiting = {};
  function answer(d, extra) { post(Object.assign({ type: "probe", ref: d.ref }, extra)); }
  function image(url) {
    return new Promise(function (done) {
      var i = new Image();
      i.onload = function () { done("loaded"); };
      i.onerror = function () { done("refused"); };
      i.src = url;
    });
  }
  // Settles as "loaded" only when bytes came back; a request that never settles counts as refused.
  function settled(attempt) {
    return Promise.race([
      Promise.resolve().then(attempt).then(function () { return "loaded"; }, function () { return "refused"; }),
      new Promise(function (done) { setTimeout(function () { done("refused"); }, 3000); }),
    ]);
  }
  window.addEventListener("message", function (e) {
    var d = e.data;
    if (!d || typeof d !== "object") return;
    if (d.type === "probe-call") {
      var id = ++next;
      waiting[id] = d.ref;
      post({ type: "call", id: id, method: d.method, args: d.args });
    } else if (d.type === "result" && d.id > 1000000000) {
      if (waiting[d.id] === undefined) return post({ type: "probe", kind: "stray", page: page, id: d.id });
      var ref = waiting[d.id];
      delete waiting[d.id];
      post({ type: "probe", ref: ref, result: d.result });
    } else if (d.type === "event" && /^(probe|late)-/.test(d.subId)) {
      // An old page's event can still arrive until the plugin reads this page's first message: its
      // subscription id is unknown here, so the page ignores it.
      post({ type: "probe", kind: "event", subId: d.subId, message: d.message });
    } else if (d.type === "probe-state") {
      Promise.all([document.fonts.load('16px "Source Sans 3"'), document.fonts.load('16px "JetBrains Mono"')]).then(function (faces) {
        answer(d, { theme: document.documentElement.getAttribute("data-theme"), rendered: document.querySelector(".ada") !== null, fonts: [faces[0].length, faces[1].length], violations: violations.slice(), secure: isSecureContext, html: document.documentElement.outerHTML + JSON.stringify(localStorage) + JSON.stringify(sessionStorage) + document.cookie });
      }, function (error) { answer(d, { error: String(error) }); });
    } else if (d.type === "probe-opened") {
      post({ type: "opened", taskId: d.task });
    } else if (d.type === "probe-late") {
      // Asked by a page that is gone before the answers: the first id is the next page's first too.
      post({ type: "call", id: 1000000001, method: "getTask", args: [d.task] });
      post({ type: "call", id: ++next, method: "subscribe", args: ["late-1", d.attempt] });
      if (d.reload) location.reload();
    } else if (d.type === "probe-frame") {
      var frame = document.createElement("iframe");
      document.body.appendChild(frame);
      var query = frame.contentWindow && frame.contentWindow.adanextQuery;
      if (typeof query !== "function") return answer(d, { frame: "no bridge" });
      query({ request: JSON.stringify({ type: "probe", kind: "stray", from: "frame" }), persistent: false, onSuccess: function () { answer(d, { frame: "answered" }); }, onFailure: function () { answer(d, { frame: "refused" }); } });
    } else if (d.type === "probe-escape") {
      var before = violations.length;
      var opened = null;
      try { opened = window.open(d.url + "popup"); } catch (error) { }
      var link = document.createElement("a");
      link.href = d.url + "link";
      link.target = "_blank";
      document.body.appendChild(link);
      link.click();
      var save = document.createElement("a");
      save.href = "data:text/plain,x";
      save.download = "x.txt";
      document.body.appendChild(save);
      save.click();
      var outer = document.createElement("iframe");
      outer.src = d.url + "frame";
      document.body.appendChild(outer);
      Promise.all([
        settled(function () { return fetch(d.url + "fetch", { mode: "no-cors" }); }),
        settled(function () { return new Promise(function (done, refuse) { var s = new WebSocket(d.url.replace("http", "ws") + "ws"); s.onopen = done; s.onerror = refuse; }); }),
        image(d.url + "image"),
        image(location.origin + "/missing.png"),
        image("data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw=="),
      ]).then(function (tries) {
        location.href = d.url + "navigate";
        setTimeout(function () { answer(d, { popup: opened === null ? "refused" : "opened", tries: tries, violated: violations.length > before, at: location.href }); }, 1500);
      });
    }
  });
  post({ type: "probe", kind: "loaded", page: page });
})();"""
