"use strict";
const mobileViewport = matchMedia("(max-width: 768px)");

function restoreMobileThread() {
  if (page !== "app") return;
  const query = new URLSearchParams(location.search), id = query.get("thread");
  if (id && state?.threads.some(t => t.root.id === id)) {
    if (activeID !== id) { setActive(id); archiveSignature = ""; renderArchive(); }
    document.body.dataset.mobileView = "thread";
  } else document.body.dataset.mobileView = query.get("view") === "decisions" || id ? "list" : "live";
  for (const button of document.querySelectorAll("[data-mobile-view-button]")) button.setAttribute("aria-pressed", String(button.dataset.mobileViewButton === (document.body.dataset.mobileView === "thread" ? "list" : document.body.dataset.mobileView)));
}

function mobileNavigate(view, replace = false) {
  if (!mobileViewport.matches || page !== "app") return;
  cancelMediaPreview();
  const url = new URL(location.href);
  url.searchParams.delete("thread"); url.searchParams.delete("view");
  if (view === "thread") url.searchParams.set("thread", activeID);
  if (view === "list") url.searchParams.set("view", "decisions");
  history[replace ? "replaceState" : "pushState"]({spindleView: view}, "", url);
  restoreMobileThread();
}

function openMobileThread() {
  if (!activeID || !mobileViewport.matches) return;
  mobileNavigate("thread");
  $("#decision-content h3")?.focus();
}

function closeMobileThread(focus = true) {
  mobileNavigate("list");
  if (focus) document.querySelector(`[data-thread-id="${CSS.escape(activeID)}"]`)?.focus();
}

document.addEventListener("DOMContentLoaded", () => {
  if (page !== "app") return;
  document.querySelectorAll("[data-mobile-view-button]").forEach(button => button.addEventListener("click", () => {
    mobileNavigate(button.dataset.mobileViewButton);
    document.querySelector(button.dataset.mobileViewButton === "live" ? "#message-text" : "#decision-search")?.focus();
  }));
  $("#back-to-decisions").addEventListener("click", () => closeMobileThread());
  window.addEventListener("popstate", () => { cancelMediaPreview(); restoreMobileThread(); });
  mobileViewport.addEventListener("change", () => { cancelMediaPreview(); if (mobileViewport.matches && activeID && !new URLSearchParams(location.search).has("view")) mobileNavigate("thread", true); else restoreMobileThread(); });
});

// Phone page: one player per recording card. The page redraws the thread when
// it changes, so a player is kept by article and asset and moved into the new
// card; playback does not restart when a reply arrives.
const phonePlayers = new Map();

function mountPhoneRecordings() {
  if (page !== "phone") return;
  const refs = new Map();
  for (const a of state?.thread ? [state.thread.root, ...(state.thread.replies || [])] : []) {
    for (const ref of a.attachments || []) if (ref.kind === "terminal-recording" && !ref.unavailable) refs.set(`${a.id}\n${ref.asset_id}`, {article: a.id, ref});
  }
  for (const [key, entry] of phonePlayers) if (!refs.has(key)) { entry.destroy(); phonePlayers.delete(key); }
  for (const host of document.querySelectorAll("#phone-context [data-rec-article]")) {
    const key = `${host.dataset.recArticle}\n${host.dataset.recAsset}`;
    const wanted = refs.get(key);
    if (!wanted) continue;
    let entry = phonePlayers.get(key);
    if (!entry) { entry = createPhoneRecordingPlayer({ref: wanted.ref, article: wanted.article, ticket: ticketID}); phonePlayers.set(key, entry); }
    host.replaceChildren(entry.root);
  }
}

function unmountPhoneRecordings() {
  for (const entry of phonePlayers.values()) entry.destroy();
  phonePlayers.clear();
}
