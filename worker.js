// One local core. It loads the same job runner as the page and works on
// the chunks the page hands it. Preset jobs run in that job runner. A
// function written on the page runs here as plain JavaScript.
"use strict";

importScripts("wasm_exec.js");

let ready = null;

function boot() {
  if (ready) return ready;
  ready = new Promise((resolve, reject) => {
    let settled = false;
    self.pdcReady = () => {
      if (!settled) { settled = true; resolve(); }
    };
    const go = new Go();
    fetch("main.wasm").then((res) => {
      if (!res.ok) throw new Error("could not load the job runner");
      const type = res.headers.get("content-type") || "";
      if (type.indexOf("application/wasm") !== -1) return WebAssembly.instantiateStreaming(res, go.importObject);
      return res.arrayBuffer().then((buf) => WebAssembly.instantiate(buf, go.importObject));
    }).then((res) => {
      go.run(res.instance).then(() => {
        if (!settled) reject(new Error("the job runner stopped"));
      }, (err) => { if (!settled) reject(err); });
    }, reject);
  });
  return ready;
}

function fail(m, msg) {
  self.postMessage({ t: "fail", run: m && m.run, token: m && m.token, msg: String(msg) });
}

self.onmessage = (e) => {
  const m = e.data;
  if (m.t === "boot") {
    boot().then(() => {
      // The job runner parks after it is ready. Wait a turn, then prove
      // this core can actually count before joining the rack.
      setTimeout(() => {
        try {
          const r = self.pdc.work("primes", 0, 0, 0, 30);
          if (!r || r.n !== 10) throw new Error("could not count");
          self.postMessage({ t: "ready" });
        } catch (err) {
          fail(null, (err && err.message) || err);
        }
      }, 0);
    }).catch((err) => fail(null, (err && err.message) || err));
    return;
  }
  if (m.t === "wasm") {
    try {
      const r = self.pdc.work(m.kind, m.param, m.i, m.lo, m.hi);
      self.postMessage({ t: "done", run: m.run, token: m.token, i: m.i, n: r.n, d: r.data || "" });
    } catch (err) {
      fail(m, (err && err.message) || err);
    }
    return;
  }
  if (m.t === "js") {
    try {
      const fn = new Function("start", "end",
        '"use strict";\n' + m.code +
        '\n;if (typeof work !== "function") throw new Error("there is no function called work(start, end)");\n' +
        "return work(start, end);\n");
      const v = fn(m.lo, m.hi);
      if (typeof v !== "number" || !isFinite(v)) {
        throw new Error("work() must return a number, it returned " + String(v));
      }
      self.postMessage({ t: "done", run: m.run, token: m.token, i: m.i, n: v, d: "" });
    } catch (err) {
      fail(m, "your function failed: " + ((err && err.message) || err));
    }
  }
};
