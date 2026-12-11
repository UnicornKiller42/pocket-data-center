// Pocket Data Center: page logic. The math, the chunk queue and the rack
// drawing live in Go (main.wasm, exposed as window.pdc). This file wires
// up the buttons, the QR codes and the direct device-to-device link.
"use strict";

const IN_FLIGHT = 3;          // chunks a remote device may hold at once
const CUSTOM_LIMIT_MS = 10000; // one slice of a custom function may run this long
const ICE = [{ urls: "stun:stun.l.google.com:19302" }];

const $ = (id) => document.getElementById(id);
const now = () => performance.now();
const role = location.hash.startsWith("#join=") ? "join" : "host";

function deviceKind() {
  const touch = matchMedia("(pointer: coarse)").matches;
  const short = Math.min(screen.width, screen.height);
  if (touch && short < 600) return "phone";
  if (touch) return "tablet";
  return "computer";
}

function setStatus(text) { $("status").textContent = text; }

// ---------- codes: shrink a connection description into a short string ----------

function b64url(bytes) {
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
function unb64url(text) {
  const s = atob(text.replace(/-/g, "+").replace(/_/g, "/"));
  const out = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
  return out;
}
async function squeeze(bytes, mode) {
  const stream = new Blob([bytes]).stream().pipeThrough(
    mode === "in" ? new CompressionStream("deflate-raw") : new DecompressionStream("deflate-raw"));
  return new Uint8Array(await new Response(stream).arrayBuffer());
}
// Only keep what a data-only link needs; TCP candidates just make the code longer.
function trimSdp(sdp) {
  return sdp.split(/\r?\n/).filter((l) => l && !/^a=candidate:.* tcp /i.test(l) &&
    !/^a=extmap-allow-mixed/.test(l)).join("\r\n") + "\r\n";
}
// Codes starting with "1" use the short form built in Go; "0" codes carry
// the browser's full text, squeezed, for the rare case the short form
// cannot hold it.
async function packDesc(desc) {
  const short = pdc.pack(desc.type, desc.sdp);
  if (short) return short;
  const text = (desc.type === "offer" ? "o" : "a") + trimSdp(desc.sdp);
  return "0" + b64url(await squeeze(new TextEncoder().encode(text), "in"));
}
async function unpackDesc(code) {
  code = code.trim();
  const at = code.indexOf("#join=");
  if (at >= 0) code = code.slice(at + 6);
  code = code.replace(/[^A-Za-z0-9_-]/g, "");
  if (code[0] === "1") {
    const r = pdc.unpack(code);
    if (r.error) throw new Error(r.error);
    return { type: r.type, sdp: r.sdp };
  }
  if (code[0] !== "0") throw new Error("this is not a Pocket Data Center code");
  const text = new TextDecoder().decode(await squeeze(unb64url(code.slice(1)), "out"));
  return { type: text[0] === "o" ? "offer" : "answer", sdp: text.slice(1) };
}
function waitForAddresses(pc) {
  return new Promise((resolve) => {
    if (pc.iceGatheringState === "complete") return resolve();
    const t = setTimeout(resolve, 4000);
    pc.addEventListener("icegatheringstatechange", () => {
      if (pc.iceGatheringState === "complete") { clearTimeout(t); resolve(); }
    });
  });
}

// ---------- QR drawing ----------

function drawQr(canvas, text) {
  const qr = qrcode(0, "L");
  qr.addData(text);
  qr.make();
  const n = qr.getModuleCount(), quiet = 4, total = n + quiet * 2;
  const scale = Math.max(2, Math.floor(600 / total));
  canvas.width = canvas.height = total * scale;
  const g = canvas.getContext("2d");
  g.fillStyle = "#fff"; g.fillRect(0, 0, canvas.width, canvas.height);
  g.fillStyle = "#000";
  for (let r = 0; r < n; r++) for (let c = 0; c < n; c++)
    if (qr.isDark(r, c)) g.fillRect((c + quiet) * scale, (r + quiet) * scale, scale, scale);
}

// ---------- rack view ----------

let lastState = null, myId = 0;
function rackWidth() {
  const m = $("measure"), charW = m.getBoundingClientRect().width / 10 || 8;
  return Math.floor($("rack").clientWidth / charW) || 40;
}
function drawRack(stateJson) {
  if (stateJson) lastState = stateJson;
  if (!lastState) return;
  $("rack").textContent = pdc.render(lastState, myId, Math.min(rackWidth(), 64));
}
window.addEventListener("resize", () => drawRack());

// ---------- jobs: what the data center computes ----------

const JOBS = {
  primes: "Counts the prime numbers (2, 3, 5, 7, 11... numbers only divisible by 1 and themselves) below a limit.",
  pi: "Throws random darts at a square. The share that lands inside the circle gives the number pi (3.14159...).",
  mandel: "Draws a famous fractal picture. Every device paints tiles, and each tile is tinted by who painted it.",
  hash: "Tries inputs until one has a fingerprint (a SHA-256 hash) that starts with zeros. More zeros means a longer hunt.",
  custom: "Run a small JavaScript function of your own. The devices split a range of numbers, each runs your function on its slices, and the answers are added up.",
};
const TINTS = ["#39ff6a", "#ffb000", "#3ad7ff", "#ff5fd2", "#ff6a5c", "#b48cff"];
const EXAMPLE = `// Count the numbers whose digits add up to 10.
function work(start, end) {
  // start is included, end is not. Return one number.
  let count = 0;
  for (let n = start; n < end; n++) {
    let sum = 0;
    for (let m = n; m > 0; m = Math.floor(m / 10)) sum += m % 10;
    if (sum === 10) count++;
  }
  return count;
}`;

function pickedJob() {
  const r = document.querySelector('input[name="job"]:checked');
  return r ? r.value : "primes";
}
function showJobOptions() {
  const k = pickedJob();
  for (const id of Object.keys(JOBS)) $("opts-" + id).hidden = id !== k;
}

// Reads the picker and returns { spec, code } or throws a sentence the person can act on.
function readPicker() {
  const kind = pickedJob();
  if (kind === "primes") return { spec: pdc.spec("primes", Number($("primeLimit").value), 0) };
  if (kind === "pi") return { spec: pdc.spec("pi", Number($("piDarts").value), 0) };
  if (kind === "mandel") return { spec: pdc.spec("mandel", 0, 0) };
  if (kind === "hash") return { spec: pdc.spec("hash", 0, Number($("hashZeros").value)) };
  const code = $("customCode").value;
  const from = Math.floor(Number($("customFrom").value)), to = Math.floor(Number($("customTo").value));
  if (!code.trim()) throw new Error("Write a function first, or press [ RESET THE EXAMPLE ].");
  if (!Number.isSafeInteger(from) || !Number.isSafeInteger(to) || from < 0 || to <= from)
    throw new Error("Pick a range that starts at 0 or more and ends after the start.");
  if (to - from > 1e12) throw new Error("That range is too big. Keep it under a trillion numbers.");
  try { new Function(code); } catch (err) { throw new Error("There is a mistake in your function: " + err.message); }
  return { spec: pdc.customSpec(from, to), code };
}

// A custom function runs in a Web Worker, away from the page. A slice that
// hangs is cut off after CUSTOM_LIMIT_MS and stops the run.
function makeRunner(code) {
  const body = '"use strict";\n' + code + '\n;self.onmessage = (e) => {\n' +
    '  try {\n' +
    '    if (typeof work !== "function") throw new Error("there is no function called work(start, end)");\n' +
    '    const v = work(e.data.lo, e.data.hi);\n' +
    '    if (typeof v !== "number" || !isFinite(v)) throw new Error("work() must return a number, it returned " + String(v));\n' +
    '    self.postMessage({ ok: true, v });\n' +
    '  } catch (err) { self.postMessage({ ok: false, msg: String((err && err.message) || err) }); }\n};\n';
  const url = URL.createObjectURL(new Blob([body], { type: "text/javascript" }));
  const worker = new Worker(url);
  let current = null, tail = Promise.resolve();
  worker.onmessage = (e) => {
    const cur = current; current = null;
    if (!cur) return;
    clearTimeout(cur.timer);
    if (e.data.ok) cur.resolve(e.data.v);
    else cur.reject(new Error("your function failed: " + e.data.msg));
  };
  worker.onerror = (e) => {
    const cur = current; current = null;
    if (cur) { clearTimeout(cur.timer); cur.reject(new Error("your function failed: " + (e.message || "unknown error"))); }
    e.preventDefault();
  };
  const one = (lo, hi) => new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      current = null; worker.terminate();
      reject(new Error("your function took longer than " + CUSTOM_LIMIT_MS / 1000 + " seconds on one slice"));
    }, CUSTOM_LIMIT_MS);
    current = { resolve, reject, timer };
    worker.postMessage({ lo, hi });
  });
  return {
    // one slice at a time, even if two are asked for together
    run(lo, hi) { const p = tail.then(() => one(lo, hi)); tail = p.catch(() => {}); return p; },
    close() { worker.terminate(); URL.revokeObjectURL(url); },
  };
}

// Does one chunk. Preset jobs run in Go (WebAssembly); custom ones in the Worker.
async function computeChunk(spec, c, runner) {
  if (spec.kind === "custom") {
    if (!runner) throw new Error("no code to run");
    return { n: await runner.run(spec.offset + c.lo, spec.offset + c.hi), data: "" };
  }
  return pdc.work(spec.kind, spec.param, c.i, c.lo, c.hi);
}

function doneText(s) {
  if (s.error) return "Stopped: " + s.error + ".";
  if (s.kind === "primes") return s.total === s.known
    ? "Done. The combined count matches the published answer." : "Done, but the count does not match the published answer.";
  if (s.kind === "hash") return s.answer ? "Found one! The input and its fingerprint are in the box below."
    : "Searched the whole range and found nothing. Try fewer zeros.";
  if (s.kind === "pi") return "Done. The estimate is in the box below.";
  if (s.kind === "mandel") return "Done. Each tile is tinted by the device that painted it.";
  return "Done. The answers from every device were added up.";
}

// ---------- the fractal picture (on the first device) ----------

const tiles = new Map();   // tile index -> { unit, pix }
let tint = true;
function fractalGeometry() { return pdc.mandelInfo(); }
function resetFractal() {
  tiles.clear();
  const g = fractalGeometry(), cv = $("fractal");
  cv.width = g.cols * g.tile; cv.height = g.rows * g.tile;
  const ctx = cv.getContext("2d");
  ctx.fillStyle = "#000"; ctx.fillRect(0, 0, cv.width, cv.height);
  $("fractalBox").hidden = false;
  drawLegend();
}
function paintTile(i, unit, pix) {
  const g = fractalGeometry(), cv = $("fractal"), ctx = cv.getContext("2d");
  const x0 = (i % g.cols) * g.tile, y0 = Math.floor(i / g.cols) * g.tile;
  const img = ctx.createImageData(g.tile, g.tile);
  const [r, gr, b] = rgb(TINTS[(unit - 1) % TINTS.length]);
  for (let k = 0; k < pix.length; k++) {
    const v = pix[k] / 255;
    if (pix[k] === 0) { img.data.set([0, 0, 0, 255], k * 4); continue; }
    if (tint) img.data.set([r * (0.12 + 0.88 * v), gr * (0.12 + 0.88 * v), b * (0.12 + 0.88 * v), 255], k * 4);
    else img.data.set([255 * v, 255 * Math.abs(Math.sin(v * 5)), 255 * (1 - v), 255], k * 4);
  }
  ctx.putImageData(img, x0, y0);
  if (tint) {
    ctx.font = "bold 11px monospace";
    const label = "U" + unit;
    ctx.fillStyle = "#000"; ctx.fillRect(x0, y0, ctx.measureText(label).width + 6, 14);
    ctx.fillStyle = TINTS[(unit - 1) % TINTS.length]; ctx.fillText(label, x0 + 3, y0 + 11);
    ctx.strokeStyle = "rgba(0,0,0,.55)"; ctx.strokeRect(x0 + .5, y0 + .5, g.tile - 1, g.tile - 1);
  }
}
function rgb(hex) { return [1, 3, 5].map((p) => parseInt(hex.slice(p, p + 2), 16)); }
function b64bytes(text) {
  const bin = atob(text), out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}
function repaintAll() { for (const [i, t] of tiles) paintTile(i, t.unit, t.pix); }
function addTile(i, unit, data) {
  const pix = b64bytes(data);
  tiles.set(i, { unit, pix });
  paintTile(i, unit, pix);
}
function drawLegend() {
  let units = [];
  try { units = JSON.parse(lastState || hostStateJson()).units; } catch (_) {}
  const el = $("legend");
  el.textContent = "";
  for (const u of units) {
    const sp = document.createElement("span");
    sp.style.color = tint ? TINTS[(u.id - 1) % TINTS.length] : "";
    sp.textContent = "[U" + u.id + " " + u.name + "] ";
    el.appendChild(sp);
  }
  $("tint").textContent = tint ? "[ TINT BY DEVICE: ON ]" : "[ TINT BY DEVICE: OFF ]";
}
function hostStateJson() { return pdc.snapshot(now()); }

// ---------- host: owns the queue ----------

const peers = new Map(); // unit id -> { ch, inFlight, ready }
const locals = new Map(); // unit id -> { worker, ready, busy, token, timer }
let localBusy = false, lastBroadcast = 0, broadcastTimer = 0;
let curSpec = null, curCode = "", hostRunner = null, runId = 0;
let spawning = false, nextLocalNumber = 2;

function hostState() { return pdc.snapshot(now()); }

function broadcast(force) {
  const t = now();
  if (!force && t - lastBroadcast < 150) {
    if (!broadcastTimer) broadcastTimer = setTimeout(() => { broadcastTimer = 0; broadcast(true); }, 150);
    return;
  }
  lastBroadcast = t;
  const s = hostState();
  drawRack(s);
  for (const [id, p] of peers) if (p.ch.readyState === "open") p.ch.send(JSON.stringify({ t: "state", s, you: id }));
  updateHostText(JSON.parse(s));
}

function updateHostText(s) {
  const online = s.units.filter((u) => u.online).length;
  $("solo").hidden = online > 1;
  $("start").disabled = s.running;
  setPickerLocked(s.running);
  if (s.running) setStatus("Working... every unit is working on its own chunks.");
  else if (s.finished || s.error) setStatus(doneText(s));
  else setStatus(online > 1 ? `${online} units are in the rack. Pick a job and press start.` : "Ready. Pick a job and press start, or add a local worker or a phone.");
  $("start").textContent = s.running ? "[ WORKING... ]" : (s.finished || s.error) ? "[ RUN IT AGAIN ]" : "[ START THE JOB ]";
  if (s.kind === "mandel") drawLegend();
  refreshLocal();
}

function setPickerLocked(locked) {
  for (const el of $("picker").querySelectorAll("input, select, textarea, button")) el.disabled = locked;
}

// Starts the loop that works through chunks on this device, unless it is already going.
function kickLocal() {
  if (localBusy) return;
  localBusy = true;
  setTimeout(localTick, 0);
}

async function localTick() {
  const r = runId;
  const c = pdc.next(myId, now());
  if (!c) { localBusy = false; broadcast(true); return; }
  try {
    const res = await computeChunk(curSpec, c, hostRunner);
    if (r === runId) finishChunk(myId, c.i, res.n, res.data);
  } catch (err) {
    if (r === runId) failRun(err.message);
    localBusy = false;
    return;
  }
  broadcast(false);
  setTimeout(localTick, 0);
}

function finishChunk(id, i, n, data) {
  if (pdc.doneValue(id, i, n, data || "", now()) && curSpec.kind === "mandel" && data) addTile(i, id, data);
}

function failRun(msg) {
  pdc.fail(msg, now());
  if (hostRunner) { hostRunner.close(); hostRunner = null; }
  broadcast(true);
}

function feed(id) {
  const p = peers.get(id);
  if (!p || !p.ready || p.ch.readyState !== "open") return;
  while (p.inFlight < IN_FLIGHT) {
    const c = pdc.next(id, now());
    if (!c) break;
    p.inFlight++;
    p.ch.send(JSON.stringify({ t: "work", c, r: runId }));
  }
}

function announceJob(id) {
  const p = peers.get(id);
  if (!p || !curSpec) return;
  // A custom function only goes to another device as text it can show; it
  // does nothing there until that person agrees.
  p.ch.send(JSON.stringify({ t: "job", spec: curSpec, code: curSpec.kind === "custom" ? curCode : "", r: runId }));
  p.ready = curSpec.kind !== "custom";
  p.inFlight = 0;
}

function localCap() {
  const cores = navigator.hardwareConcurrency || 2;
  return Math.max(1, Math.min(7, cores - 1));
}

function refreshLocal() {
  const extra = locals.size;
  const total = extra + 1;
  let note = extra === 0
    ? "One worker is in this tab. Add a local worker to split the job across cores on this computer. A phone can still join below."
    : total + " workers on this computer: this tab plus " + extra + " local " + (extra === 1 ? "worker" : "workers") + ". Each line in the rack is one worker's share and speed; throughput at the bottom is their combined speed.";
  if (extra >= localCap()) note += " Every spare core is already in the rack.";
  $("localNote").textContent = note;
  $("addLocal").disabled = spawning || extra >= localCap();
  $("runTwo").disabled = spawning || pdc.running();
}

function feedLocal(id) {
  const slot = locals.get(id);
  if (!slot || !slot.ready || slot.busy || !curSpec || !pdc.running()) return;
  const c = pdc.next(id, now());
  if (!c) return;
  slot.busy = true;
  slot.token += 1;
  const token = slot.token;
  const run = runId;
  if (curSpec.kind === "custom") {
    slot.timer = setTimeout(() => {
      if (run !== runId || token !== slot.token) return;
      clearTimeout(slot.timer);
      locals.delete(id);
      try { slot.worker.terminate(); } catch (_) {}
      pdc.drop(id);
      failRun("your function took longer than " + (CUSTOM_LIMIT_MS / 1000) + " seconds on one slice");
    }, CUSTOM_LIMIT_MS);
    slot.worker.postMessage({
      t: "js", code: curCode, lo: curSpec.offset + c.lo, hi: curSpec.offset + c.hi,
      i: c.i, run: run, token: token,
    });
  } else {
    slot.worker.postMessage({
      t: "wasm", kind: curSpec.kind, param: curSpec.param, i: c.i, lo: c.lo, hi: c.hi,
      run: run, token: token,
    });
  }
}

function feedLocals() {
  for (const id of locals.keys()) feedLocal(id);
}

function onLocalCrash(id, msg) {
  const slot = locals.get(id);
  if (!slot) return;
  clearTimeout(slot.timer);
  locals.delete(id);
  try { slot.worker.terminate(); } catch (_) {}
  pdc.drop(id);
  if (pdc.running()) failRun(msg);
  else setStatus("A local worker stopped (" + msg + ").");
  for (const other of locals.keys()) feedLocal(other);
  if (pdc.running()) kickLocal();
  broadcast(true);
}

function onLocalMessage(id, m) {
  const slot = locals.get(id);
  if (!slot) return;
  if (m.run !== runId || m.token !== slot.token) return;
  if (m.t === "done") {
    clearTimeout(slot.timer);
    slot.busy = false;
    finishChunk(id, m.i, m.n, m.d);
    broadcast(false);
    feedLocal(id);
  } else if (m.t === "fail") {
    clearTimeout(slot.timer);
    slot.busy = false;
    failRun(String(m.msg || "a local worker could not finish").slice(0, 160));
  }
}

function spawnOne() {
  return new Promise((resolve, reject) => {
    const worker = new Worker("worker.js");
    let settled = false;
    const finish = (err) => {
      if (settled) return;
      settled = true;
      clearTimeout(bootTimer);
      worker.terminate();
      reject(err);
    };
    const bootTimer = setTimeout(() => finish(new Error("it took too long to start")), 20000);
    worker.onerror = (ev) => {
      ev.preventDefault();
      finish(new Error(ev.message || "the worker stopped"));
    };
    worker.onmessage = (ev) => {
      const m = ev.data;
      if (m.t === "ready") {
        if (settled) return;
        settled = true;
        clearTimeout(bootTimer);
        const id = pdc.addUnit("local " + nextLocalNumber++);
        const slot = { worker: worker, ready: true, busy: false, token: 0, timer: 0 };
        locals.set(id, slot);
        worker.onmessage = (e2) => onLocalMessage(id, e2.data);
        worker.onerror = (ev) => {
          ev.preventDefault();
          onLocalCrash(id, ev.message || "a local worker stopped");
        };
        broadcast(true);
        if (pdc.running()) feedLocal(id);
        setStatus("A local worker joined. " + (1 + locals.size) + " units are in the rack.");
        resolve(id);
      } else if (m.t === "fail") {
        finish(new Error(m.msg || "the worker stopped"));
      }
    };
    worker.postMessage({ t: "boot" });
  });
}

async function addLocalWorker() {
  if (spawning || locals.size >= localCap()) return false;
  spawning = true;
  refreshLocal();
  try {
    await spawnOne();
    return true;
  } catch (err) {
    setStatus("Could not add a local worker (" + err.message + ").");
    return false;
  } finally {
    spawning = false;
    refreshLocal();
  }
}

async function runWithTwo() {
  if (spawning || pdc.running()) return;
  if (locals.size < 1) {
    const ok = await addLocalWorker();
    if (!ok) return;
  }
  startJob();
}

function startJob(from) {
  if (pdc.running()) return;
  let pick;
  try { pick = readPicker(); }
  catch (err) {
    setStatus(err.message);
    if (from && from.ch.readyState === "open") from.ch.send(JSON.stringify({ t: "note", text: err.message }));
    return;
  }
  if (hostRunner) { hostRunner.close(); hostRunner = null; }
  curSpec = JSON.parse(pick.spec);
  curCode = pick.code || "";
  runId++;
  if (curSpec.kind === "custom") hostRunner = makeRunner(curCode);
  pdc.configure(pick.spec);
  if (curSpec.kind === "mandel") resetFractal(); else $("fractalBox").hidden = true;
  pdc.start(now());
  for (const slot of locals.values()) {
    clearTimeout(slot.timer);
    slot.busy = false;
  }
  for (const id of peers.keys()) announceJob(id);
  for (const id of peers.keys()) feed(id);
  feedLocals();
  broadcast(true);
  kickLocal();
}

let invitePc = null, inviteCh = null;

async function makeInvite() {
  $("copyInvite").disabled = true;
  $("copyCode").disabled = true;
  $("inviteWait").textContent = "Preparing an invite...";
  const pc = new RTCPeerConnection({ iceServers: ICE });
  const ch = pc.createDataChannel("work");
  invitePc = pc; inviteCh = ch;
  wireHostChannel(pc, ch);
  await pc.setLocalDescription(await pc.createOffer());
  await waitForAddresses(pc);
  const code = await packDesc(pc.localDescription);
  const link = location.href.split("#")[0] + "#join=" + code;
  drawQr($("inviteQr"), link);
  $("inviteQr").dataset.link = link;
  $("inviteQr").dataset.code = code;
  $("copyInvite").disabled = false;
  $("copyCode").disabled = false;
  $("inviteWait").textContent = "Scan with the phone's camera, or copy the pairing link.";
}

function wireHostChannel(pc, ch) {
  let id = 0;
  ch.onopen = () => { ch.send(JSON.stringify({ t: "hello" })); };
  ch.onmessage = (e) => {
    const m = JSON.parse(e.data);
    if (m.t === "hi") {
      const names = JSON.parse(hostState()).units.map((u) => u.name);
      let name = String(m.name || "device").slice(0, 16), k = 2, base = name;
      while (names.includes(name)) name = base + " " + k++;
      id = pdc.addUnit(name);
      peers.set(id, { ch, inFlight: 0, ready: false });
      setStatus(`A ${base} joined the data center.`);
      $("answerIn").value = "";
      makeInvite();             // fresh invite for the next device
      if (pdc.running()) announceJob(id);
      feed(id);
      broadcast(true);
    } else if (m.t === "done" && id) {
      if (m.r !== runId) return;
      const p = peers.get(id);
      if (p) p.inFlight = Math.max(0, p.inFlight - 1);
      finishChunk(id, m.i, m.n, m.d);
      feed(id);
      broadcast(false);
    } else if (m.t === "ready" && id && m.r === runId) {
      const p = peers.get(id);
      if (p) { p.ready = true; feed(id); broadcast(true); }
    } else if (m.t === "no" && id && m.r === runId) {
      pdc.sitOut(id);
      const p = peers.get(id);
      if (p) p.ready = false;
      for (const other of peers.keys()) feed(other);
      feedLocals();
      if (pdc.running()) kickLocal();
      setStatus("The other device did not want to run that code, so it sits this one out.");
      broadcast(true);
    } else if (m.t === "fail" && id && m.r === runId) {
      failRun(String(m.msg || "a device could not finish").slice(0, 160));
    } else if (m.t === "start") {
      startJob(peers.get(id));
    }
  };
  const lost = () => {
    if (!id || !peers.has(id)) return;
    peers.delete(id);
    pdc.drop(id);
    setStatus("A device left. Its unfinished chunks went back in the queue.");
    for (const other of peers.keys()) feed(other);
    feedLocals();
    if (pdc.running()) kickLocal();
    broadcast(true);
  };
  ch.onclose = lost;
  pc.onconnectionstatechange = () => { if (["failed", "closed"].includes(pc.connectionState)) lost(); };
}

async function acceptAnswer(code) {
  if (!invitePc) return;
  try {
    const desc = await unpackDesc(code);
    if (desc.type !== "answer") throw new Error("that is an invite, not a reply");
    setStatus("Linking the devices...");
    await invitePc.setRemoteDescription(desc);
    stopCamera();
  } catch (err) {
    setStatus("That reply code did not work (" + err.message + "). Try again.");
  }
}

let camStream = null, camTimer = 0;
async function startCamera() {
  if (camStream) return stopCamera();
  try {
    camStream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment" } });
  } catch (err) {
    setStatus("No camera available. Copy the reply code on the phone and paste it below instead.");
    return;
  }
  const v = $("cam");
  v.srcObject = camStream; v.hidden = false; await v.play();
  $("scan").textContent = "[ STOP THE CAMERA ]";
  const c = document.createElement("canvas"), g = c.getContext("2d", { willReadFrequently: true });
  const look = () => {
    if (!camStream) return;
    if (v.videoWidth) {
      c.width = v.videoWidth; c.height = v.videoHeight;
      g.drawImage(v, 0, 0);
      const hit = jsQR(g.getImageData(0, 0, c.width, c.height).data, c.width, c.height);
      if (hit && hit.data) { acceptAnswer(hit.data); return; }
    }
    camTimer = setTimeout(look, 200);
  };
  look();
}
function stopCamera() {
  clearTimeout(camTimer);
  if (camStream) camStream.getTracks().forEach((t) => t.stop());
  camStream = null;
  $("cam").hidden = true;
  $("scan").textContent = "[ SCAN THE PHONE'S CODE ]";
}

function startHost() {
  const first = JSON.parse(pdc.spec("primes", 0, 0));
  curSpec = first;
  pdc.newJob(first.n, first.chunk);
  myId = pdc.addUnit(deviceKind());
  $("host").hidden = false;
  $("local").hidden = false;
  $("picker").hidden = false;
  $("customCode").value = EXAMPLE;
  $("resetExample").onclick = () => { $("customCode").value = EXAMPLE; };
  for (const r of document.querySelectorAll('input[name="job"]')) r.onchange = showJobOptions;
  showJobOptions();
  $("tint").onclick = () => { tint = !tint; repaintAll(); drawLegend(); };
  $("start").disabled = false;
  $("start").onclick = () => startJob();
  $("connect").onclick = () => acceptAnswer($("answerIn").value);
  $("scan").onclick = startCamera;
  $("copyInvite").onclick = async () => {
    await copyText($("inviteQr").dataset.link || "");
    $("inviteWait").textContent = "Pairing link copied. Open it in another tab or on another device.";
  };
  $("copyCode").onclick = async () => {
    await copyText($("inviteQr").dataset.code || "");
    $("inviteWait").textContent = "Pairing code copied.";
  };
  $("addLocal").onclick = () => { addLocalWorker(); };
  $("runTwo").onclick = () => { runWithTwo(); };
  refreshLocal();
  broadcast(true);
  makeInvite().catch((err) => setStatus("Could not prepare an invite: " + err.message));
}

// ---------- joiner: does the work it is handed ----------

let hostCh = null;
const queue = [];
let working = false;
let jobSpec = null, jobRun = 0, joinRunner = null;

function send(obj) { if (hostCh && hostCh.readyState === "open") hostCh.send(JSON.stringify(obj)); }

async function joinTick() {
  const c = queue.shift();
  if (!c) { working = false; return; }
  const r = jobRun, spec = jobSpec;
  try {
    const res = await computeChunk(spec, c, joinRunner);
    if (r === jobRun) send({ t: "done", i: c.i, n: res.n, d: res.data, r });
  } catch (err) {
    if (r === jobRun) { queue.length = 0; send({ t: "fail", msg: err.message, r }); }
  }
  setTimeout(joinTick, 0);
}

// The other device wants this one to run its code: show the code and ask first.
function askToRun(code, run) {
  $("codeView").textContent = code;
  $("confirm").hidden = false;
  setStatus("The other device would like this one to run some code. Read it below and choose.");
  $("runIt").onclick = () => {
    $("confirm").hidden = true;
    joinRunner = makeRunner(code);
    send({ t: "ready", r: run });
  };
  $("noRun").onclick = () => {
    $("confirm").hidden = true;
    send({ t: "no", r: run });
    setStatus("You said no. This device sits this run out.");
  };
}

async function startJoin() {
  $("join").hidden = false;
  $("start").hidden = true;
  setStatus("You were invited to join a data center.");
  $("rack").textContent = "";
  const pc = new RTCPeerConnection({ iceServers: ICE });
  pc.ondatachannel = (e) => {
    const ch = e.channel;
    hostCh = ch;
    ch.onopen = () => {
      ch.send(JSON.stringify({ t: "hi", name: deviceKind() }));
      $("join").hidden = true;
      history.replaceState(null, "", location.pathname + location.search);
      setStatus("Linked! This device is now a unit in the rack. The first device picks the job.");
      $("start").hidden = false;
      $("start").disabled = false;
      $("start").onclick = () => ch.send(JSON.stringify({ t: "start" }));
    };
    ch.onmessage = (ev) => {
      const m = JSON.parse(ev.data);
      if (m.t === "job") {
        queue.length = 0;
        jobSpec = m.spec; jobRun = m.r;
        if (joinRunner) { joinRunner.close(); joinRunner = null; }
        $("confirm").hidden = true;
        if (m.spec.kind === "custom") askToRun(m.code, m.r);
        else send({ t: "ready", r: m.r });
      } else if (m.t === "work") {
        if (m.r !== jobRun) return;
        queue.push(m.c);
        if (!working) { working = true; setTimeout(joinTick, 0); }
      } else if (m.t === "note") {
        setStatus(m.text);
      } else if (m.t === "state") {
        myId = m.you;
        drawRack(m.s);
        const s = JSON.parse(m.s);
        if (!s.running) queue.length = 0;
        $("start").disabled = s.running;
        $("start").textContent = s.running ? "[ WORKING... ]" : (s.finished || s.error) ? "[ RUN IT AGAIN ]" : "[ START THE JOB ]";
        if (s.running) { if ($("confirm").hidden) setStatus("Working... this device is doing its share."); }
        else if (s.finished || s.error) { $("confirm").hidden = true; setStatus(doneText(s)); }
      }
    };
    ch.onclose = () => { setStatus("Lost the link to the first device. Reload it there and scan again."); $("start").disabled = true; };
  };
  try {
    const offer = await unpackDesc(location.hash.slice(6));
    await pc.setRemoteDescription(offer);
    await pc.setLocalDescription(await pc.createAnswer());
    await waitForAddresses(pc);
    const code = await packDesc(pc.localDescription);
    drawQr($("answerQr"), code);
    $("answerOut").value = code;
    $("copyAnswer").disabled = false;
    $("answerWait").textContent = "Waiting for the first device to read it...";
    $("copyAnswer").onclick = async () => { await copyText(code); $("answerWait").textContent = "Copied. Paste it on the first device and press connect."; };
    if (navigator.share) {
      $("shareAnswer").hidden = false;
      $("shareAnswer").onclick = () => navigator.share({ text: code }).catch(() => {});
    }
  } catch (err) {
    setStatus("This invite link did not work (" + err.message + "). Ask for a fresh one.");
  }
}

async function copyText(text) {
  try { await navigator.clipboard.writeText(text); }
  catch (_) {
    const t = document.createElement("textarea"); t.value = text; document.body.appendChild(t);
    t.select(); document.execCommand("copy"); t.remove();
  }
}

// ---------- boot ----------

window.pdcReady = () => {
  if (role === "join") startJoin(); else startHost();
};
(async () => {
  if (!window.RTCPeerConnection || !window.CompressionStream) {
    setStatus("This browser is missing a feature this page needs. Try a recent Chrome, Safari or Firefox.");
  }
  const go = new Go();
  try {
    const res = await WebAssembly.instantiateStreaming(fetch("main.wasm"), go.importObject);
    go.run(res.instance);
  } catch (err) {
    setStatus("Could not load the job runner: " + err.message);
  }
})();
