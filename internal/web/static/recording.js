"use strict";

// Terminal recording player and attach flow (terminal-sharing S6, S8, S9).
// Captured text reaches the page only through textContent. Elements are made
// with document.createElement, class names come from a fixed list, and colors
// are class numbers 0-15 or rgb() built from integers checked to be 0-255.

const RECORDING_WINDOW_MS = 60000;
const RECORDING_ATTRS = ["bold", "faint", "italic", "underline", "reverse"];
const RECORDING_CUBE = [0, 95, 135, 175, 215, 255];
const RECORDING_MAX_TEXT = 4096;

const isByte = (v) => Number.isInteger(v) && v >= 0 && v <= 255;

// Returns {cls} for the 16 theme colors, {css} for other colors, or null.
function recordingColor(c) {
  if (!c || typeof c !== "object") return null;
  if (c.kind === "16" || c.kind === "256") {
    const i = c.index;
    if (!isByte(i)) return null;
    if (i < 16) return {cls: String(i)};
    if (i < 232) {
      const n = i - 16;
      return {css: `rgb(${RECORDING_CUBE[Math.floor(n / 36)]},${RECORDING_CUBE[Math.floor(n / 6) % 6]},${RECORDING_CUBE[n % 6]})`};
    }
    const gray = 8 + (i - 232) * 10;
    return {css: `rgb(${gray},${gray},${gray})`};
  }
  if (c.kind === "rgb" && isByte(c.r) && isByte(c.g) && isByte(c.b)) return {css: `rgb(${c.r},${c.g},${c.b})`};
  return null;
}

function validFrame(f) {
  return f && typeof f === "object" && Number.isInteger(f.ms) && Array.isArray(f.lines) && f.lines.length <= 100 &&
    f.lines.every((line) => Array.isArray(line) && line.length <= 400 && line.every((s) => s && typeof s.text === "string" && s.text.length <= RECORDING_MAX_TEXT));
}

function recordingSpanNode(span) {
  const classes = [];
  const attrs = Array.isArray(span.attrs) ? span.attrs.filter((a) => RECORDING_ATTRS.includes(a)) : [];
  for (const a of attrs) classes.push(`rec-${a}`);
  let fg = recordingColor(span.fg), bg = recordingColor(span.bg);
  if (attrs.includes("reverse")) {
    const was = fg;
    fg = bg || {cls: "ink"};
    bg = was || {cls: "text"};
  }
  const style = {};
  for (const [name, color, prop] of [["fg", fg, "color"], ["bg", bg, "backgroundColor"]]) {
    if (!color) continue;
    if (color.cls) classes.push(`rec-${name}-${color.cls}`);
    else style[prop] = color.css;
  }
  if (!classes.length && !Object.keys(style).length) return document.createTextNode(span.text);
  const node = document.createElement("span");
  node.textContent = span.text;
  if (classes.length) node.className = classes.join(" ");
  Object.assign(node.style, style);
  return node;
}

function drawRecordingFrame(pre, frame, textOnly) {
  if (textOnly) {
    pre.textContent = frame.lines.map((line) => line.map((s) => s.text).join("")).join("\n");
    return;
  }
  const nodes = [];
  frame.lines.forEach((line, i) => {
    if (i) nodes.push(document.createTextNode("\n"));
    for (const span of line) nodes.push(recordingSpanNode(span));
  });
  pre.replaceChildren(...nodes);
}

function recordingButton(label, className) {
  const b = document.createElement("button");
  b.type = "button";
  b.className = `button secondary rec-button ${className}`;
  b.textContent = label;
  return b;
}

// createRecordingPlayer fills host with a player for one recording. article is
// "" for a recording that is not attached yet.
function createRecordingPlayer(host, {ref, article, onStart}) {
  const duration = Math.max(0, Number(ref.duration_ms) || 0);
  const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const windows = new Map();
  const controller = new AbortController();
  let pos = 0, playing = false, speed = 1, textOnly = false, started = false, gone = "", timer = 0, last = 0;
  let shown = null, shownText = false, said = "", finished = false, destroyed = false;

  const root = document.createElement("div");
  root.className = "rec-player";
  const pre = document.createElement("pre");
  pre.className = "rec-screen";
  pre.tabIndex = 0;
  pre.setAttribute("role", "group");
  pre.setAttribute("aria-label", `Terminal screen, ${ref.alt_text}`);
  const controls = document.createElement("div");
  controls.className = "rec-controls";
  const play = recordingButton("Play", "rec-play");
  const back = recordingButton("Back 5 s", "rec-back");
  const forward = recordingButton("Forward 5 s", "rec-forward");
  const speedButton = recordingButton("Speed 1x", "rec-speed");
  const textButton = recordingButton("Text only", "rec-text");
  textButton.setAttribute("aria-pressed", "false");
  controls.append(play, back, forward, speedButton, textButton);
  const clockEl = document.createElement("p");
  clockEl.className = "rec-clock form-hint";
  clockEl.setAttribute("aria-hidden", "true");
  // The one polite live region. It is rewritten only when the state changes,
  // never on a timer tick.
  const status = document.createElement("p");
  status.className = "rec-status";
  status.setAttribute("role", "status");
  status.setAttribute("aria-live", "polite");
  status.setAttribute("aria-atomic", "true");
  root.append(pre, controls, clockEl, status);
  host.replaceChildren(root);

  const base = (word) => `${word} at ${recordingClock(pos)} of ${recordingClock(duration)}${speed === 2 ? ", speed 2x" : ""}`;
  const say = (text) => { if (text !== said) { said = text; status.textContent = text; } };
  const lastWindow = () => Math.floor(Math.max(0, duration - 1) / RECORDING_WINDOW_MS);
  const windowOf = (ms) => Math.min(Math.floor(Math.max(0, ms) / RECORDING_WINDOW_MS), lastWindow());

  function ensure(k) {
    if (k > lastWindow() || windows.has(k) || gone) return;
    const entry = {frames: null};
    windows.set(k, entry);
    const query = new URLSearchParams({asset: ref.asset_id, from: String(k * RECORDING_WINDOW_MS), to: String((k + 1) * RECORDING_WINDOW_MS)});
    if (article) query.set("article", article);
    fetch(`/api/recordings/frames?${query}`, {headers: requestHeaders(), signal: AbortSignal.any([controller.signal, AbortSignal.timeout(15000)])})
      .then(async (response) => {
        if (response.status === 404) { gone = "Terminal recording no longer available"; return; }
        const body = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(body.error || "The recording could not be loaded.");
        if (!Array.isArray(body.frames) || !body.frames.every(validFrame)) throw new Error("The gateway sent a frame outside the allowed text and attributes.");
        entry.frames = body.frames;
      })
      .catch((error) => {
        if (controller.signal.aborted) return;
        windows.delete(k);
        gone = gone || (error.name === "TimeoutError" ? "The recording took too long to load. Close and try again." : error.message);
      })
      .finally(() => { if (!destroyed) update(); });
  }

  function frameAt(ms) {
    const entry = windows.get(windowOf(ms));
    if (!entry?.frames?.length) return null;
    let found = entry.frames[0];
    for (const f of entry.frames) { if (f.ms <= ms) found = f; else break; }
    return found;
  }

  function update() {
    if (destroyed) return;
    ensure(windowOf(pos));
    ensure(windowOf(pos) + 1);
    const frame = frameAt(pos);
    if (frame && (frame !== shown || shownText !== textOnly)) { drawRecordingFrame(pre, frame, textOnly); shown = frame; shownText = textOnly; }
    clockEl.textContent = `${recordingClock(pos)} / ${recordingClock(duration)}`;
    play.textContent = playing ? "Pause" : "Play";
    speedButton.textContent = `Speed ${speed}x`;
    speedButton.setAttribute("aria-label", `Speed ${speed}x, switch to ${speed === 1 ? 2 : 1}x`);
    textButton.setAttribute("aria-pressed", String(textOnly));
    for (const b of [play, back, forward]) b.disabled = Boolean(gone);
    if (gone) { stop(); say(gone); }
  }

  function stop() { playing = false; clearInterval(timer); timer = 0; }

  function tick() {
    const now = performance.now(), dt = now - last;
    last = now;
    if (!frameAt(pos)) return; // buffering: do not advance past frames that are not loaded
    pos = Math.min(duration, pos + dt * speed);
    if (pos >= duration) { stop(); finished = true; update(); say(base("Finished")); return; }
    update();
  }

  function start() {
    if (gone) return;
    if (pos >= duration) pos = 0;
    finished = false; playing = true; last = performance.now();
    clearInterval(timer);
    timer = setInterval(tick, 100);
    if (!started) { started = true; onStart?.(); }
    update();
    say(base("Playing"));
  }
  function pause() { stop(); update(); say(base("Paused")); }
  function seek(delta) {
    pos = Math.min(duration, Math.max(0, Math.floor(pos / 1000) * 1000 + delta));
    // Round to whole seconds so the stated time and the frame agree.
    finished = false;
    update();
    say(base(playing ? "Playing" : "Paused"));
  }

  play.addEventListener("click", () => (playing ? pause() : start()));
  back.addEventListener("click", () => seek(-5000));
  forward.addEventListener("click", () => seek(5000));
  speedButton.addEventListener("click", () => { speed = speed === 1 ? 2 : 1; update(); say(base(playing ? "Playing" : finished ? "Finished" : "Paused")); });
  textButton.addEventListener("click", () => { textOnly = !textOnly; update(); say(`Text only ${textOnly ? "on" : "off"}. ${base(playing ? "Playing" : "Paused")}`); });

  ensure(0);
  update();
  say(base("Paused"));
  const ready = setInterval(() => {
    if (destroyed || gone || frameAt(0)) {
      clearInterval(ready);
      if (!destroyed && !gone && !reduced && !started) start();
    }
  }, 50);

  return {
    get started() { return started; },
    destroy() { destroyed = true; stop(); clearInterval(ready); controller.abort(); host.replaceChildren(); },
  };
}

let recordingTarget = null, recordingPlayer = null, recordingChosen = null, recordingViewSource = null, recordingViewPlayer = null;

function recordingHitText(hit) {
  const s = Math.max(0, Math.floor((Number(hit.time_ms) || 0) / 1000));
  const where = hit.line > 0 ? `line ${hit.line}` : "scrollback";
  return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")} (${where})`;
}

function updateRecordingAttach() {
  const button = $("#recording-attach");
  if (!recordingChosen) { button.disabled = true; return; }
  button.disabled = recordingChosen.hits.length ? !$("#recording-reviewed").checked : !recordingPlayer?.started;
}

function showRecordingList() {
  recordingPlayer?.destroy(); recordingPlayer = null; recordingChosen = null;
  $("#recording-review").hidden = true; $("#recording-list").hidden = false; $("#recording-intro").hidden = false;
  $("#recording-attach").hidden = true; $("#recording-attach").disabled = true; $("#recording-back").hidden = true;
  $("#recording-title").textContent = "Attach terminal recording";
}

function chooseRecording(item) {
  recordingChosen = item;
  $("#recording-list").hidden = true; $("#recording-intro").hidden = true; $("#recording-review").hidden = false;
  $("#recording-attach").hidden = false; $("#recording-back").hidden = false;
  $("#recording-title").textContent = item.caption;
  $("#recording-reviewed").checked = false;
  const hits = $("#recording-hits"), list = $("#recording-hits-list");
  hits.hidden = !item.hits.length;
  list.replaceChildren(...item.hits.map((h) => { const li = document.createElement("li"); li.textContent = recordingHitText(h); return li; }));
  $("#recording-hits-text").textContent = item.hits.length ? `${item.hits.length} possible secret${item.hits.length === 1 ? "" : "s"} found at these positions. Review before attaching.` : "";
  $("#recording-note").textContent = item.hits.length ? "" : "No possible secrets were found by the scan.";
  recordingPlayer = createRecordingPlayer($("#recording-player"), {ref: item.ref, article: "", onStart: updateRecordingAttach});
  updateRecordingAttach();
  $("#recording-player .rec-play").focus();
}

async function openRecordingAttach(kind, opener) {
  const draft = kind === "decision" ? drafts.decision : (drafts.replies[activeID] ??= {text: $("#reply-text").value});
  if (!draft || draft.uncertain || opener.closest("form")?.dataset.busy || (draft.attachments?.length || 0) >= 10) return;
  recordingTarget = {draft, opener};
  showRecordingList();
  const dialog = $("#recording-dialog"), list = $("#recording-list");
  list.replaceChildren();
  $("#recording-note").textContent = "Loading recordings…";
  dialog.showModal();
  try {
    const response = await fetch("/api/recordings", {headers: requestHeaders(), signal: AbortSignal.timeout(10000)});
    const body = await response.json();
    if (!response.ok) throw new Error(body.error || "Recordings could not be listed.");
    if (!dialog.open) return;
    const taken = new Set((draft.attachments || []).map((a) => a.asset_id));
    const items = (body.recordings || []).filter((r) => !taken.has(r.id) && r.ref);
    $("#recording-note").textContent = items.length ? "" : "No unattached recordings. Record one with “spindle record”, then open this again.";
    for (const item of items) {
      item.hits = Array.isArray(item.hits) ? item.hits : [];
      const li = document.createElement("li");
      const b = document.createElement("button");
      b.type = "button";
      b.className = "button secondary rec-choice";
      b.textContent = `${item.caption} · ${recordingClock(item.duration_ms)} · ${item.cols}x${item.rows}${item.hits.length ? ` · ${item.hits.length} possible secret${item.hits.length === 1 ? "" : "s"}` : ""}`;
      b.addEventListener("click", () => chooseRecording(item));
      li.append(b);
      list.append(li);
    }
  } catch (error) {
    if (dialog.open) $("#recording-note").textContent = error.name === "TimeoutError" ? "Listing recordings timed out. Close and try again." : error.message;
  }
}

function findAttachment(articleID, assetID) {
  for (const thread of state?.threads || []) {
    for (const article of [thread.root, ...(thread.replies || [])]) {
      if (article.id !== articleID) continue;
      const ref = (article.attachments || []).find((a) => a.asset_id === assetID);
      if (ref) return ref;
    }
  }
  return null;
}

function openRecordingView(button) {
  const articleID = button.dataset.recordingArticle, assetID = button.dataset.recordingPlay;
  const ref = findAttachment(articleID, assetID);
  if (!ref || ref.unavailable) return;
  recordingViewPlayer?.destroy();
  recordingViewSource = button;
  $("#recording-view-title").textContent = `Terminal recording · ${ref.alt_text}`;
  $("#recording-view-dialog").showModal();
  recordingViewPlayer = createRecordingPlayer($("#recording-view-player"), {ref, article: articleID});
  $("#recording-view-player .rec-play").focus();
}

document.addEventListener("DOMContentLoaded", () => {
  if (page !== "app") return;
  document.addEventListener("click", (event) => {
    const add = event.target.closest("[data-add-recording]");
    if (add) openRecordingAttach(add.dataset.addRecording, add);
    const play = event.target.closest("[data-recording-play]");
    if (play) openRecordingView(play);
  });
  $("#cancel-recording").addEventListener("click", () => $("#recording-dialog").close());
  $("#recording-back").addEventListener("click", () => { showRecordingList(); $("#recording-list button")?.focus(); });
  $("#recording-reviewed").addEventListener("change", updateRecordingAttach);
  $("#recording-attach").addEventListener("click", () => {
    if (!recordingChosen || !recordingTarget || $("#recording-attach").disabled) return;
    const draft = recordingTarget.draft;
    draft.attachments ??= [];
    if (draft.attachments.length >= 10) { $("#recording-note").textContent = "Attach at most 10 images or recordings."; return; }
    if (!draft.attachments.some((a) => a.asset_id === recordingChosen.ref.asset_id)) draft.attachments.push(recordingChosen.ref);
    persistDrafts(); renderAttachmentDrafts();
    $("#recording-dialog").close();
  });
  $("#recording-dialog").addEventListener("close", () => {
    recordingPlayer?.destroy(); recordingPlayer = null; recordingChosen = null;
    recordingTarget?.opener.focus();
  });
  $("#close-recording-view").addEventListener("click", () => $("#recording-view-dialog").close());
  $("#recording-view-dialog").addEventListener("close", () => {
    recordingViewPlayer?.destroy(); recordingViewPlayer = null;
    const source = recordingViewSource;
    const target = source?.isConnected ? source : source && document.querySelector(`[data-recording-play="${CSS.escape(source.dataset.recordingPlay)}"][data-recording-article="${CSS.escape(source.dataset.recordingArticle)}"]`);
    target?.focus({preventScroll: true});
  });
  window.addEventListener("pagehide", () => { recordingPlayer?.destroy(); recordingViewPlayer?.destroy(); });
});
