"use strict";

// Live viewer page (terminal-sharing S14-S17). The link carries a one-use code
// in the URL fragment. The page removes it from the address bar, exchanges it
// for a viewer cookie, then watches the share with EventSource. Frames are
// drawn by frame.js (createElement and textContent only). The page has no
// input element and sends nothing to the publisher.

(() => {
  const statusEl = document.getElementById("watch-status");
  const noticeEl = document.getElementById("watch-notice");
  const screenEl = document.getElementById("watch-screen");
  const toggle = document.getElementById("watch-text");

  // Back-off delays between reconnect attempts: about 30 s in all.
  const RETRY_DELAYS = [1000, 2000, 4000, 8000, 15000];

  let textOnly = false, lastFrame = null, source = null, timer = 0;
  let ended = false, shown = false, rejoining = false, attempt = 0, shareID = "", said = "";

  const mmss = (ms) => {
    const s = Math.floor(Math.max(0, Number(ms) || 0) / 1000);
    return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
  };
  // The one live region is rewritten only when the words change.
  const say = (text) => { if (text !== said) { said = text; statusEl.textContent = text; } };
  const note = (text) => { noticeEl.textContent = text; noticeEl.hidden = !text; };
  const sentence = (text) => {
    const t = String(text || "").trim().slice(0, 200);
    if (!t) return "";
    return t[0].toUpperCase() + t.slice(1) + (/[.!?]$/.test(t) ? "" : ".");
  };

  function refusalText(reason, response) {
    switch (reason) {
      case "expired": return "This viewing link has expired. Ask the owner for a new one.";
      case "used": return "This viewing link was already used. Each link works once. Ask the owner for a new one.";
      case "unknown": return "This viewing link is not valid. Check that you copied all of it.";
      case "ended": return "This share has ended.";
      case "full": return "This share is full: 5 viewers at most. Your link was not used up. Open it again later.";
      case "rate_limited": {
        const wait = Number.parseInt(response.headers.get("Retry-After") || "", 10);
        const seconds = Number.isInteger(wait) && wait > 0 && wait <= 3600 ? wait : 60;
        return `Too many attempts. Wait ${seconds} second${seconds === 1 ? "" : "s"}, then open the link again.`;
      }
    }
    return `Could not join the share (status ${response.status}). Open the link again.`;
  }

  function closeStream() {
    clearTimeout(timer);
    timer = 0;
    if (source) { source.close(); source = null; }
  }

  function draw() {
    if (lastFrame) drawRecordingFrame(screenEl, lastFrame, textOnly);
  }

  function onEvent(event) {
    let data;
    try { data = JSON.parse(event.data); } catch { return; }
    if (!data || typeof data !== "object") return;
    if (data.ended && typeof data.ended === "object") {
      ended = true;
      closeStream();
      note("");
      // Some reasons already say it ("The gateway restarted; this share has ended.").
      // A removed or expired viewer is told so; the share itself goes on.
      const why = sentence(data.ended.reason);
      say(data.ended.viewer_only === true || /this share has ended\.$/i.test(why) ? why : `${why} This share has ended.`.trim());
      return;
    }
    if (data.skipped === true) { note("You were behind; skipped to the current screen."); return; }
    if (!data.frame || !validFrame(data.frame)) return;
    lastFrame = data.frame;
    draw();
    attempt = 0;
    if (!shown) {
      shown = true;
      if (rejoining) {
        rejoining = false;
        note("");
        say(`Rejoined at ${mmss(data.elapsed_ms)}. Output from while you were away is not replayed.`);
      } else {
        say(`Watching live · joined at ${mmss(data.elapsed_ms)}`);
      }
    }
  }

  function onDrop() {
    closeStream();
    if (ended) return;
    if (shown) { rejoining = true; shown = false; }
    if (attempt >= RETRY_DELAYS.length) {
      say("Could not reconnect to this share. Open a viewing link again, or ask the owner for a new one.");
      return;
    }
    say("Connection lost. Reconnecting…");
    timer = setTimeout(connect, RETRY_DELAYS[attempt++]);
  }

  function connect() {
    if (ended) return;
    source = new EventSource(`/api/shares/${encodeURIComponent(shareID)}/watch`);
    source.onmessage = onEvent;
    // EventSource would retry by itself, but only the page knows when to stop.
    source.onerror = onDrop;
  }

  async function start() {
    const code = new URLSearchParams(location.hash.slice(1)).get("code") || "";
    // Before any network call, so the code never stays in the address bar,
    // history entry or a copied URL.
    if (location.hash) history.replaceState(null, "", location.pathname + location.search);
    if (!code || code.length > 200) {
      say("This page needs a viewing link from the person who is sharing. Ask them for a link.");
      return;
    }
    let response;
    try {
      response = await fetch("/api/share-session", {
        method: "POST",
        headers: {"X-Spindle-Client": "1", "Content-Type": "application/json"},
        body: JSON.stringify({code}),
        credentials: "same-origin",
        signal: AbortSignal.timeout(10000),
      });
    } catch {
      say("Could not reach the gateway. Check your connection, then open the link again.");
      return;
    }
    const body = await response.json().catch(() => ({}));
    if (!response.ok) { say(refusalText(body.reason, response)); return; }
    if (typeof body.share_id !== "string" || !/^[0-9a-f]{8,64}$/.test(body.share_id)) {
      say("The gateway's reply was not understood. Open the link again.");
      return;
    }
    shareID = body.share_id;
    connect();
  }

  toggle.addEventListener("click", () => {
    textOnly = !textOnly;
    toggle.setAttribute("aria-pressed", String(textOnly));
    draw();
  });
  window.addEventListener("pagehide", closeStream);
  start();
})();
