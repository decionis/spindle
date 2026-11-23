"use strict";

// Recording player for the paired phone page. It asks the device-scoped route
// for frames and draws them with frame.js, which must load first. Frames are
// text and attributes only; nothing captured reaches the page except through
// textContent.

const PHONE_WINDOW_MS = 60000;

function phoneRecordingButton(label, className) {
  const b = document.createElement("button");
  b.type = "button";
  b.className = `button secondary rec-button ${className}`;
  b.textContent = label;
  return b;
}

// createPhoneRecordingPlayer returns {root, destroy}. The caller puts root in
// the page, and may move it to another parent without restarting playback.
function createPhoneRecordingPlayer({ref, article, ticket}) {
  const duration = Math.max(0, Number(ref.duration_ms) || 0);
  const windows = new Map();
  const controller = new AbortController();
  let pos = 0, playing = false, speed = 1, textOnly = false, gone = "", timer = 0, last = 0;
  let shown = null, shownText = false, said = "", destroyed = false;

  const root = document.createElement("div");
  root.className = "rec-player";
  const pre = document.createElement("pre");
  pre.className = "rec-screen";
  pre.tabIndex = 0;
  pre.setAttribute("role", "group");
  pre.setAttribute("aria-label", `Terminal screen, ${ref.alt_text}`);
  const controls = document.createElement("div");
  controls.className = "rec-controls";
  const play = phoneRecordingButton("Play", "rec-play");
  const back = phoneRecordingButton("Back 5 s", "rec-back");
  const forward = phoneRecordingButton("Forward 5 s", "rec-forward");
  const speedButton = phoneRecordingButton("Speed 1x", "rec-speed");
  const textButton = phoneRecordingButton("Text only", "rec-text");
  textButton.setAttribute("aria-pressed", "false");
  controls.append(play, back, forward, speedButton, textButton);
  const clockEl = document.createElement("p");
  clockEl.className = "rec-clock form-hint";
  clockEl.setAttribute("aria-hidden", "true");
  // The one polite status line. It changes only when the state changes.
  const status = document.createElement("p");
  status.className = "rec-status";
  status.setAttribute("role", "status");
  status.setAttribute("aria-live", "polite");
  status.setAttribute("aria-atomic", "true");
  root.append(pre, controls, clockEl, status);

  const base = (word) => `${word} at ${recordingClock(pos)} of ${recordingClock(duration)}${speed === 2 ? ", speed 2x" : ""}`;
  const say = (text) => { if (text !== said) { said = text; status.textContent = text; } };
  const lastWindow = () => Math.floor(Math.max(0, duration - 1) / PHONE_WINDOW_MS);
  const windowOf = (ms) => Math.min(Math.floor(Math.max(0, ms) / PHONE_WINDOW_MS), lastWindow());

  function ensure(k) {
    if (k > lastWindow() || windows.has(k) || gone) return;
    const entry = {frames: null};
    windows.set(k, entry);
    const query = new URLSearchParams({ticket, article, asset: ref.asset_id, from: String(k * PHONE_WINDOW_MS), to: String((k + 1) * PHONE_WINDOW_MS)});
    fetch(`/api/handoff/recordings/frames?${query}`, {headers: requestHeaders(), signal: AbortSignal.any([controller.signal, AbortSignal.timeout(15000)])})
      .then(async (response) => {
        if (response.status === 404 || response.status === 403) { gone = "This recording is no longer shared with this phone."; return; }
        const body = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(body.error || "The recording could not be loaded.");
        if (!Array.isArray(body.frames) || !body.frames.every(validFrame)) throw new Error("The gateway sent a frame outside the allowed text and attributes.");
        entry.frames = body.frames;
      })
      .catch((error) => {
        if (controller.signal.aborted) return;
        windows.delete(k);
        gone = gone || (error.name === "TimeoutError" ? "The recording took too long to load. Reload to try again." : error.message);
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
    if (!frameAt(pos)) return; // buffering: do not pass frames that are not loaded
    pos = Math.min(duration, pos + dt * speed);
    if (pos >= duration) { stop(); update(); say(base("Finished")); return; }
    update();
  }

  function start() {
    if (gone) return;
    if (pos >= duration) pos = 0;
    playing = true; last = performance.now();
    clearInterval(timer);
    timer = setInterval(tick, 100);
    update();
    say(base("Playing"));
  }
  function pause() { stop(); update(); say(base("Paused")); }
  function seek(delta) {
    pos = Math.min(duration, Math.max(0, Math.floor(pos / 1000) * 1000 + delta));
    update();
    say(base(playing ? "Playing" : "Paused"));
  }

  play.addEventListener("click", () => (playing ? pause() : start()));
  back.addEventListener("click", () => seek(-5000));
  forward.addEventListener("click", () => seek(5000));
  speedButton.addEventListener("click", () => { speed = speed === 1 ? 2 : 1; update(); say(base(playing ? "Playing" : "Paused")); });
  textButton.addEventListener("click", () => { textOnly = !textOnly; update(); say(`Text only ${textOnly ? "on" : "off"}. ${base(playing ? "Playing" : "Paused")}`); });

  ensure(0);
  update();
  say(base("Paused"));

  return {root, destroy() { destroyed = true; stop(); controller.abort(); root.remove(); }};
}
