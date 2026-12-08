// Pocket Data Center: page logic. The math, the chunk queue and the rack
// drawing live in Go (main.wasm, exposed as window.pdc). This file wires
// up the buttons, the QR codes and the direct device-to-device link.
"use strict";

const JOB_N = 10000000000;    // count primes below ten billion
const CHUNK = 10000000;       // 10 million numbers per chunk -> 1000 chunks
const IN_FLIGHT = 3;          // chunks a remote device may hold at once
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

// ---------- host: owns the queue ----------

const peers = new Map(); // unit id -> { ch, inFlight }
let localBusy = false, lastBroadcast = 0, broadcastTimer = 0;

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
  if (s.running) setStatus("Working... every device is counting its own chunks.");
  else if (s.finished) setStatus(s.total === s.known
    ? "Done. The combined count matches the published answer." : "Done, but the count does not match the published answer.");
  else setStatus(online > 1 ? `${online} devices are linked. Press start.` : "Ready. Press start, or add a phone first.");
  $("start").textContent = s.running ? "[ WORKING... ]" : s.finished ? "[ RUN IT AGAIN ]" : "[ START THE JOB ]";
}

function localTick() {
  const c = pdc.next(myId, now());
  if (!c) { localBusy = false; broadcast(true); return; }
  localBusy = true;
  const found = pdc.count(c.lo, c.hi);
  pdc.done(myId, c.i, found, now());
  broadcast(false);
  setTimeout(localTick, 0);
}

function feed(id) {
  const p = peers.get(id);
  if (!p || p.ch.readyState !== "open") return;
  while (p.inFlight < IN_FLIGHT) {
    const c = pdc.next(id, now());
    if (!c) break;
    p.inFlight++;
    p.ch.send(JSON.stringify({ t: "work", c }));
  }
}

function startJob() {
  if (pdc.running()) return;
  pdc.start(now());
  for (const p of peers.values()) p.inFlight = 0;
  for (const id of peers.keys()) feed(id);
  broadcast(true);
  if (!localBusy) setTimeout(localTick, 0);
}

let invitePc = null, inviteCh = null;

async function makeInvite() {
  $("copyInvite").disabled = true;
  $("inviteWait").textContent = "Preparing an invite...";
  const pc = new RTCPeerConnection({ iceServers: ICE });
  const ch = pc.createDataChannel("work");
  invitePc = pc; inviteCh = ch;
  wireHostChannel(pc, ch);
  await pc.setLocalDescription(await pc.createOffer());
  await waitForAddresses(pc);
  const link = location.href.split("#")[0] + "#join=" + await packDesc(pc.localDescription);
  drawQr($("inviteQr"), link);
  $("inviteQr").dataset.link = link;
  $("copyInvite").disabled = false;
  $("inviteWait").textContent = "Scan with the phone's normal camera app.";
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
      peers.set(id, { ch, inFlight: 0 });
      setStatus(`A ${base} joined the data center.`);
      $("answerIn").value = "";
      makeInvite();             // fresh invite for the next device
      feed(id);
      broadcast(true);
    } else if (m.t === "done" && id) {
      const p = peers.get(id);
      if (p) p.inFlight = Math.max(0, p.inFlight - 1);
      pdc.done(id, m.i, m.n, now());
      feed(id);
      broadcast(false);
    } else if (m.t === "start") {
      startJob();
    }
  };
  const lost = () => {
    if (!id || !peers.has(id)) return;
    peers.delete(id);
    pdc.drop(id);
    setStatus("A device left. Its unfinished chunks went back in the queue.");
    for (const other of peers.keys()) feed(other);
    if (pdc.running() && !localBusy) setTimeout(localTick, 0);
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
  pdc.newJob(JOB_N, CHUNK);
  myId = pdc.addUnit(deviceKind());
  $("host").hidden = false;
  $("start").disabled = false;
  $("start").onclick = startJob;
  $("connect").onclick = () => acceptAnswer($("answerIn").value);
  $("scan").onclick = startCamera;
  $("copyInvite").onclick = async () => {
    await copyText($("inviteQr").dataset.link);
    $("inviteWait").textContent = "Link copied. Open it in another tab or on another device.";
  };
  broadcast(true);
  makeInvite().catch((err) => setStatus("Could not prepare an invite: " + err.message));
}

// ---------- joiner: does the work it is handed ----------

let hostCh = null;
const queue = [];
let working = false;

function joinTick() {
  const c = queue.shift();
  if (!c) { working = false; return; }
  working = true;
  const n = pdc.count(c.lo, c.hi);
  if (hostCh && hostCh.readyState === "open") hostCh.send(JSON.stringify({ t: "done", i: c.i, n }));
  setTimeout(joinTick, 0);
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
      setStatus("Linked! This device is now a unit in the rack.");
      $("start").hidden = false;
      $("start").disabled = false;
      $("start").onclick = () => ch.send(JSON.stringify({ t: "start" }));
    };
    ch.onmessage = (ev) => {
      const m = JSON.parse(ev.data);
      if (m.t === "work") { queue.push(m.c); if (!working) setTimeout(joinTick, 0); }
      else if (m.t === "state") {
        myId = m.you;
        drawRack(m.s);
        const s = JSON.parse(m.s);
        $("start").disabled = s.running;
        $("start").textContent = s.running ? "[ WORKING... ]" : s.finished ? "[ RUN IT AGAIN ]" : "[ START THE JOB ]";
        if (s.running) setStatus("Working... this device is counting its share.");
        else if (s.finished) setStatus(s.total === s.known ? "Done. The combined count matches the published answer." : "Done, but the count does not match.");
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
