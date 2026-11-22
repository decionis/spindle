"use strict";

// "Live share" panel of the workspace (N4). A browser cannot run a local
// command, so `spindle share -- command` starts the share. This panel shows up
// while that share is active and lets the owner see the audience and the time
// left, create a viewer link, remove one viewer and stop the share. When no
// share is active it shows one line saying how to start one.
//
// Everything is built with createElement and textContent. Words that viewers
// read (the stop and removal reasons) come from the gateway, not from here.
// This file relies on app.js for $, page, requestHeaders, loadSession, post and
// clock.

(() => {
  if (typeof page === "undefined" || page !== "app") return;
  const idleEl = $("#share-idle");
  const panelEl = $("#share-panel");
  const summaryEl = $("#share-summary");
  const viewersEl = $("#share-viewers");
  const statusEl = $("#share-status");
  const linkButton = $("#share-link-button");
  const stopButton = $("#share-stop-button");
  const linkDialog = $("#share-link-dialog");
  const linkInput = $("#share-link");
  const linkStatus = $("#share-link-status");
  const linkExpiry = $("#share-link-expiry");
  const confirmDialog = $("#share-confirm-dialog");
  if (!idleEl || !panelEl || !confirmDialog) return;

  const POLL_MS = 2000;
  let current = null;       // last reply of GET /api/shares while a share is active
  let fetchedAt = 0;        // performance.now() when current arrived
  let viewerSignature = "";
  let opener = null;        // the control that opened the dialog now showing
  let busy = false;

  const mmss = (ms) => {
    const s = Math.floor(Math.max(0, Number(ms) || 0) / 1000);
    return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
  };
  const shortID = (id) => String(id).slice(0, 6);
  // The polite region holds one sentence. What the owner just did is kept for a
  // few seconds, so the audience count that follows does not talk over it.
  let quietUntil = 0;
  const say = (text, fromAction = false) => {
    statusEl.textContent = text;
    if (fromAction) quietUntil = performance.now() + 4000;
  };

  function summaryText() {
    const waited = performance.now() - fetchedAt;
    const elapsed = current.elapsed_ms + waited;
    const left = Math.max(0, current.remaining_ms - waited);
    return `${current.audience} watching · elapsed ${mmss(elapsed)} · ${mmss(left)} left`;
  }

  function renderViewers() {
    const list = Array.isArray(current.viewers) ? current.viewers : [];
    const signature = list.map((v) => `${v.id}:${v.watching}`).join(",");
    if (signature === viewerSignature) return;
    viewerSignature = signature;
    const focusedID = document.activeElement?.dataset?.viewerId;
    const hadFocus = viewersEl.contains(document.activeElement);
    const rows = list.map((viewer) => {
      const item = document.createElement("li");
      const label = document.createElement("span");
      label.textContent = `Viewer ${shortID(viewer.id)} · joined at ${mmss(viewer.joined_ms)}${viewer.watching ? "" : " · not connected"}`;
      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "button secondary small";
      remove.dataset.viewerId = viewer.id;
      remove.textContent = "Remove";
      remove.setAttribute("aria-label", `Remove viewer ${shortID(viewer.id)}`);
      remove.addEventListener("click", () => askRemove(viewer, remove));
      item.append(label, remove);
      return item;
    });
    if (!rows.length) {
      const none = document.createElement("li");
      none.className = "share-no-viewers";
      none.textContent = "Nobody is watching yet. Create a viewer link and send it.";
      rows.push(none);
    }
    viewersEl.replaceChildren(...rows);
    if (hadFocus) {
      const same = focusedID && [...viewersEl.querySelectorAll("button")].find((b) => b.dataset.viewerId === focusedID);
      (same || linkButton).focus();
    }
  }

  function show(data) {
    const was = current;
    current = data;
    fetchedAt = performance.now();
    if (!was) {
      panelEl.hidden = false;
      idleEl.hidden = true;
      viewerSignature = "";
      say("A live share is running.");
    } else if (was.audience !== data.audience && performance.now() > quietUntil) {
      say(`${data.audience} watching.`);
    }
    renderViewers();
    summaryEl.textContent = summaryText();
  }

  function hide() {
    if (!current) return;
    const hadFocus = panelEl.contains(document.activeElement) || linkDialog.open || confirmDialog.open;
    if (linkDialog.open) linkDialog.close();
    if (confirmDialog.open) confirmDialog.close();
    current = null;
    viewerSignature = "";
    panelEl.hidden = true;
    idleEl.hidden = false;
    say("The live share ended.");
    if (hadFocus) idleEl.focus();
  }

  async function poll() {
    if (document.hidden) return;
    let data;
    try {
      const response = await fetch("/api/shares", {headers: requestHeaders(), signal: AbortSignal.timeout(8000)});
      if (!response.ok) return;
      data = await response.json();
    } catch { return; }
    if (data && data.active === true && typeof data.id === "string") show(data);
    else hide();
  }

  // Focus goes back to the control that opened the dialog. A removed viewer's
  // button is gone by then, so the panel's first control takes it instead.
  function restoreFocus() {
    const target = opener && opener.isConnected && !opener.closest("[hidden]") ? opener : (panelEl.hidden ? idleEl : (viewersEl.querySelector("button") || linkButton));
    opener = null;
    target.focus();
  }
  linkDialog.addEventListener("close", restoreFocus);
  confirmDialog.addEventListener("close", restoreFocus);

  // ---- viewer link ----
  linkButton.addEventListener("click", async () => {
    if (!current || busy) return;
    busy = true;
    opener = linkButton;
    try {
      await loadSession();
      const link = await post(`/api/shares/${encodeURIComponent(current.id)}/links`, {});
      linkInput.value = link.url;
      linkStatus.textContent = "";
      linkExpiry.textContent = `Works once. Expires at ${clock(link.expires)}. Anyone with it can watch this terminal screen live, read only, until the share ends.`;
      linkDialog.showModal();
      linkInput.select();
      say("Viewer link created. It works once.", true);
    } catch (error) {
      opener = null;
      say(`Could not create a viewer link. ${error.message}`);
    } finally { busy = false; }
  });
  $("#share-link-close").addEventListener("click", () => linkDialog.close());
  $("#share-link-copy").addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(linkInput.value);
      linkStatus.textContent = "Link copied.";
    } catch {
      linkInput.select();
      linkStatus.textContent = document.execCommand?.("copy") ? "Link copied." : "Select the link and copy it.";
    }
  });

  // ---- remove a viewer, stop the share ----
  let confirmAction = null;
  function ask({title, text, ok, cancel, from, run, done}) {
    opener = from;
    $("#share-confirm-title").textContent = title;
    $("#share-confirm-text").textContent = text;
    $("#share-confirm-ok").textContent = ok;
    $("#share-confirm-cancel").textContent = cancel;
    $("#share-confirm-error").textContent = "";
    $("#share-confirm-error").hidden = true;
    confirmAction = {run, done};
    confirmDialog.showModal();
  }
  function askRemove(viewer, from) {
    const name = shortID(viewer.id);
    ask({
      title: `Remove viewer ${name}?`,
      text: "They are told the owner removed them, and the same link cannot be used to rejoin. Everyone else keeps watching.",
      ok: "Remove this viewer", cancel: "Keep viewer", from,
      run: async () => {
        try { await post(`/api/shares/${encodeURIComponent(current.id)}/viewers/${encodeURIComponent(viewer.id)}/remove`, {}); }
        catch (error) { if (error.status !== 404) throw error; } // already gone
      },
      done: () => say(`Viewer ${name} removed.`, true),
    });
  }
  stopButton.addEventListener("click", () => {
    if (!current) return;
    ask({
      title: "Stop sharing?",
      text: "Everyone watching is told the owner stopped sharing. The spindle share command in your terminal ends the command it was sharing.",
      ok: "Stop this share", cancel: "Keep sharing", from: stopButton,
      run: () => post(`/api/shares/${encodeURIComponent(current.id)}/stop`, {}),
      done: () => hide(),
    });
  });
  $("#share-confirm-cancel").addEventListener("click", () => confirmDialog.close());
  $("#share-confirm-ok").addEventListener("click", async () => {
    if (!confirmAction || busy) return;
    busy = true;
    const okButton = $("#share-confirm-ok");
    okButton.disabled = true;
    const {run, done} = confirmAction;
    try {
      await loadSession();
      await run();
      confirmDialog.close();
      done();
      poll();
    } catch (error) {
      const el = $("#share-confirm-error");
      el.textContent = error.message || "That did not work. Try again.";
      el.hidden = false;
    } finally {
      busy = false;
      okButton.disabled = false;
    }
  });

  setInterval(() => { if (current) summaryEl.textContent = summaryText(); }, 1000);
  const timer = setInterval(poll, POLL_MS);
  document.addEventListener("visibilitychange", poll);
  window.addEventListener("pagehide", () => clearInterval(timer));
  poll();
})();
