"use strict";

const $ = (selector) => document.querySelector(selector);
const page = document.body.dataset.page;
let ticketID = new URLSearchParams(location.search).get("ticket") || "";
let pairingCode = new URLSearchParams(location.hash.slice(1)).get("pair") || "";
if (pairingCode) history.replaceState(null, "", location.pathname);
let hosted = false, csrf = "", sessionReady = false, sessionLoading, currentHandoff = "";
// el(tag, attrs, ...children) builds DOM without markup strings. An attribute
// value of false, null or undefined is omitted; true sets an empty attribute.
// Children may be nodes, strings (text), nested arrays, or null/false (skipped).
function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs || {})) {
    if (value !== false && value !== null && value !== undefined) node.setAttribute(name, value === true ? "" : String(value));
  }
  node.append(...children.flat(Infinity).filter((c) => c !== null && c !== undefined && c !== false));
  return node;
}
const clock = (value) => new Date(value).toLocaleTimeString([], {hour: "2-digit", minute: "2-digit"});
const sourceKey = message => message.event_id || message.id;
function sourcePayload(draft) {
  // Preserve an already submitted legacy request's byte-for-byte identity.
  let legacy = false;
  try { legacy = draft.fingerprint && JSON.parse(draft.fingerprint).message_ids; } catch { /* Invalid old local metadata starts a fresh request. */ }
  return !legacy && draft.sources.every(m => m.event_id)
    ? {source_event_ids: draft.sources.map(m => m.event_id).sort()}
    : {message_ids: draft.sources.map(m => m.id).sort()};
}
function sourceIdentities(root) {
  return (root.sources || []).map(m => `Network: ${m.network_id}\nServer message: ${m.id}\nEvent: ${m.event_id}\nActor: ${m.actor_id || 'unverified display name: ' + m.author}`).join('\n\n');
}
function rememberedSources() {
  const legacy = new Map(), result = new Set();
  for (const message of state.messages) {
    const key = sourceKey(message);
    legacy.set(message.id, !legacy.has(message.id) || legacy.get(message.id) === key ? key : "");
  }
  for (const thread of state.threads) {
    if (thread.missing_root) continue;
    if (thread.root.sources?.length) thread.root.sources.forEach(source => result.add(sourceKey(source)));
    else for (const id of thread.root.source_ids || []) {
      // A legacy msgid must not imply that a different network was archived.
      const key = legacy.get(id);
      if (key) result.add(key);
    }
  }
  return result;
}
// The empty-state markup the page ships with, kept as nodes to restore later.
const archiveEmpty = [...($("#decision-content")?.childNodes || [])].map((n) => n.cloneNode(true));
let state, selected = new Set(), activeID = "", currentFilter = "";
let archiveVisible = 50;
let liveSignature = "", archiveSignature = "", phoneSignature = "";
let fetchSequence = 0, appliedSequence = 0, gatewayOnline = false, phoneEnded = false;
let storageKey = "", guideKey = "", guideHidden = false, toastTimer;
let drafts = {chat: {text: ""}, replies: {}, phone: {text: ""}, decision: null};

function readStorage(storage, key, fallback) {
  try { return JSON.parse(storage.getItem(key)) ?? fallback; } catch { return fallback; }
}
function writeStorage(storage, key, value) {
  try { storage.setItem(key, JSON.stringify(value)); } catch { /* In-memory drafts still work. */ }
}
function persistDrafts() {
  if (storageKey) writeStorage(sessionStorage, storageKey, {...drafts, selected: [...selected], activeID});
}
function loadDrafts() {
  if (storageKey) return;
  storageKey = `spindle:drafts:v1:${page === "phone" ? ticketID : state.workspace_id}`;
  const saved = readStorage(sessionStorage, storageKey, {});
  drafts = {
    chat: saved.chat && typeof saved.chat.text === "string" ? saved.chat : {text: ""},
    replies: saved.replies && typeof saved.replies === "object" ? saved.replies : {},
    phone: saved.phone && typeof saved.phone.text === "string" ? saved.phone : {text: ""},
    decision: saved.decision && Array.isArray(saved.decision.sources) ? saved.decision : null,
  };
  if (page === "app") {
    selected = new Set((Array.isArray(saved.selected) ? saved.selected : []).map(id => {
      const matches = state.messages.filter(m => m.id === id);
      return matches.length === 1 ? sourceKey(matches[0]) : id;
    }));
    activeID = typeof saved.activeID === "string" ? saved.activeID : "";
    $("#message-text").value = drafts.chat.text;
    guideKey = `spindle:guide:v1:${state.workspace_id}`;
    guideHidden = readStorage(localStorage, guideKey, false) === true;
  } else if (page === "phone") {
    $("#phone-text").value = drafts.phone.text;
  }
}
function toast(text, bad = false) {
  const el = $("#toast");
  if (!el) return;
  el.textContent = text;
  el.hidden = false;
  el.classList.toggle("error", bad);
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, bad ? 9000 : 4500);
}
function showError(selector, text = "") {
  const el = $(selector);
  el.textContent = text;
  el.hidden = !text;
}
function validateText(text, limit, label) {
  if (!text.trim()) throw new Error(`${label} cannot be empty.`);
  if (new TextEncoder().encode(text).length > limit) {
    throw new Error(`${label} is too long. Use at most ${limit} bytes; emoji and some letters use more than one byte.`);
  }
}
function requestHeaders() {
  return {"X-Spindle-Client": "1", ...(csrf ? {"X-Spindle-CSRF": csrf} : {}), ...(page === "phone" ? {"X-Spindle-Device": "1"} : {})};
}
async function loadSession() {
  if (sessionReady) return;
  if (sessionLoading) return sessionLoading;
  sessionLoading = (async () => {
    let value;
    if (page === "phone" && pairingCode) {
      value = await post("/api/device-session", {code: pairingCode});
      pairingCode = "";
    } else {
      const response = await fetch(page === "phone" ? "/api/device-session" : "/api/session", {headers: requestHeaders(), signal: AbortSignal.timeout(10000)});
      if (response.status === 401 && page === "app") { location.replace("/login"); throw new Error("Sign in required"); }
      if (!response.ok) throw Object.assign(new Error("Open a fresh phone pairing link from your workspace."), {status: response.status});
      value = await response.json();
    }
    hosted = Boolean(value.hosted);
    csrf = value.csrf || "";
    if (page === "phone" && hosted) {
      ticketID = value.ticket_id;
      $("#phone-mode").textContent = "PAIRED PHONE";
    }
    if (page === "app") $("#sign-out").hidden = !hosted;
    sessionReady = true;
  })();
  try { await sessionLoading; } finally { sessionLoading = null; }
}
async function post(path, body) {
  let res;
  try {
    res = await fetch(path, {
      method: "POST", headers: {"Content-Type": "application/json", ...requestHeaders()},
      body: JSON.stringify(body), signal: AbortSignal.timeout(16000),
    });
  } catch {
    throw Object.assign(new Error("The response could not be confirmed. Your draft is kept; retry it to check the result."), {ambiguous: true});
  }
  let result;
  try { result = await res.json(); } catch {
    throw Object.assign(new Error("The response could not be read. Retry this draft to check the result."), {ambiguous: true});
  }
  if (res.status === 401 && page === "app") location.assign("/login");
  if (!res.ok) throw Object.assign(new Error(result.error || "The action could not be completed."), {status: res.status});
  return result;
}
async function submitDraft(path, body, draft, idField = "request_id") {
  const fingerprint = JSON.stringify(body);
  if (!draft.requestID || (draft.fingerprint && draft.fingerprint !== fingerprint)) {
    draft.requestID = crypto.randomUUID();
  }
  draft.fingerprint = fingerprint;
  persistDrafts();
  try {
    const result = await post(path, {...body, [idField]: draft.requestID});
    draft.uncertain = false;
    return result;
  } catch (error) {
    draft.uncertain = Boolean(error.ambiguous);
    persistDrafts();
    throw error;
  }
}
async function busyForm(form, errorSelector, action) {
  if (form.dataset.busy) return;
  form.dataset.busy = "1";
  form.setAttribute("aria-busy", "true");
  showError(errorSelector);
  updateControls();
  try { await action(); } catch (error) { showError(errorSelector, error.message); } finally {
    delete form.dataset.busy;
    form.removeAttribute("aria-busy");
    updateControls();
  }
}
function controls(formID, enabled, draft) {
  const form = $(formID);
  if (!form) return;
  const busy = Boolean(form.dataset.busy);
  form.querySelectorAll('button[type="submit"]').forEach((button) => { button.disabled = busy || !enabled; });
  form.querySelectorAll("input,textarea").forEach((input) => { input.readOnly = !state || busy || Boolean(draft?.uncertain); });
}
function updateControls() {
  renderAttachmentDrafts();
  if (page === "app") {
    $("#show-guide").disabled = !state;
    controls("#message-form", gatewayOnline && state?.irc_online, drafts.chat);
    controls("#resurrect-form", gatewayOnline, drafts.decision);
    controls("#reply-form", gatewayOnline && Boolean(activeID), drafts.replies[activeID]);
    $("#resurrect-button").disabled = !drafts.decision && selected.size === 0;
    $("#resurrect-button").textContent = drafts.decision ? "Resume decision" : "Resurrect";
    $("#discard-decision").disabled = Boolean($("#resurrect-form").dataset.busy) || Boolean(drafts.decision?.uncertain);
  } else if (page === "phone") {
    controls("#phone-form", gatewayOnline && !phoneEnded && Boolean(state?.thread), drafts.phone);
  }
}
function showConnectivity() {
  if (page === "app") {
    status("#irc-status", gatewayOnline && state?.irc_online, "Live room");
    status("#nntp-status", gatewayOnline && state?.nntp_online, "Archive");
    $("#notice").textContent = gatewayOnline ? state?.notice || "" : "Reconnecting to the workspace. Your drafts are kept in this browser tab.";
    $("#notice").hidden = !$("#notice").textContent;
    $("#message-hint").textContent = gatewayOnline && state?.irc_online ? "Enter to send · Draft kept in this browser tab" : "Live room offline · Keep writing; your draft stays here";
    $(".live-badge").textContent = gatewayOnline && state?.irc_online ? "LIVE" : "OFFLINE";
  } else if (page === "phone") {
    $("#phone-connection").hidden = gatewayOnline;
    $("#phone-connection").textContent = "Reconnecting. Your unsent reply is kept in this browser tab.";
  }
  updateControls();
}
function status(selector, online, name) {
  const el = $(selector);
  el.className = `connection ${online ? "online" : "offline"}`;
  el.textContent = `${name} ${online ? "connected" : "offline"}`;
}
async function refresh() {
  const seq = ++fetchSequence;
  try {
    await loadSession();
    const path = page === "phone" ? `/api/handoff?ticket=${encodeURIComponent(ticketID)}` : "/api/state";
    const response = await fetch(path, {headers: requestHeaders(), signal: AbortSignal.timeout(10000)});
    if (seq < appliedSequence) return;
    if (page === "phone" && [401, 403, 410].includes(response.status)) {
      appliedSequence = seq;
      gatewayOnline = true;
      phoneEnded = true;
      renderPhone();
      showConnectivity();
      return;
    }
    if (response.status === 401 && page === "app") location.replace("/login");
    if (!response.ok) throw new Error("Workspace unavailable");
    const data = await response.json();
    if (seq < appliedSequence) return;
    appliedSequence = seq;
    state = data;
    gatewayOnline = navigator.onLine;
    loadDrafts();
    if (page === "app") renderApp();
    if (page === "phone") renderPhone();
    showConnectivity();
    reconcileMediaPreview();
  } catch (error) {
    if (seq < appliedSequence) return;
    gatewayOnline = false;
    cancelMediaPreview("Preview cancelled while reconnecting.");
    showConnectivity();
    if (page === "phone" && [401, 403, 410].includes(error.status)) {
      phoneEnded = true;
      renderPhone();
      $("#phone-connection").textContent = error.message;
    }
  }
}
function renderApp() {
  $("#environment-label").textContent = state.lab ? "LOCAL PROTOCOL LAB" : "CONNECTED GATEWAY";
  $("#workspace-context").textContent = state.lab ? "Systems lab" : "Workspace";
  $("#identity-name").textContent = state.nick;
  $("#identity-context").textContent = state.lab ? "Local demo identity" : "IRC identity";
  $("#room-description").textContent = state.lab ? "Fictional sample team · Local protocol lab" : "Live conversation with your IRC room";
  $("#side-count").textContent = state.threads.length;
  $("#archive-count").textContent = String(state.threads.length).padStart(2, "0");
  selected = new Set([...selected].filter((id) => state.messages.some((m) => sourceKey(m) === id)));
  renderLive();
  renderArchive();
  restoreMobileThread();
  renderGuide();
  const outstanding = state.pending_operations || [];
  const pending = outstanding.filter((op) => op.state !== "failed" && !op.needs_original);
  const legacy = outstanding.filter(op => op.needs_original);
  const failed = outstanding.filter((op) => op.state === "failed" && !op.needs_original);
  const deliveries = state.pending_deliveries || 0;
  $("#pending-status").hidden = !outstanding.length && !deliveries;
  const plural = (n, one, many) => n === 1 ? one : many;
  $("#pending-status").replaceChildren(
    pending.length ? el("p", {}, el("strong", {}, `${pending.length} queued decision${plural(pending.length, "", "s")} or repl${plural(pending.length, "y", "ies")}.`), ` Kept on this device; saving will resume when the archive connects. ${pending.map((op) => op.subject || "Earlier draft").join(" · ")}`) : null,
    deliveries ? el("p", {}, el("strong", {}, `Saved; ${deliveries} live-room announcement${plural(deliveries, "", "s")} pending.`), " The archive already has your work.") : null,
    failed.map((op) => el("p", {}, el("strong", {}, `Not saved: ${op.subject || "Earlier draft"}.`), " The submitted draft is kept on this device. ", el("button", {type: "button", class: "button secondary small", "data-retry-operation": op.id}, "Retry saved draft"))),
    legacy.map((op) => el("p", {}, el("strong", {}, "Original article needed."), " This older operation did not store its full draft. ", el("a", {href: `/api/operations/template?id=${encodeURIComponent(op.id)}`, download: true}, "Download recovery template"), ", fill it with the exact original title, body and context, then ", el("button", {type: "button", class: "button secondary small", "data-recover-original": op.id}, "Restore original article"), ". The stored hash must match; missing text cannot be recreated.")),
  );
  $("#trace-lines").replaceChildren(...state.trace.slice(-14).map((t) => el("div", {class: "trace-line"}, el("span", {}, clock(t.time)), el("span", {class: `protocol ${t.protocol === "NNTP" ? "nntp" : "irc"}`}, t.protocol), el("span", {class: "detail"}, `${t.direction === "out" ? "→" : "←"} ${t.detail}`))));
}
function renderLive() {
  const signature = JSON.stringify([state.messages, [...selected], state.threads.map((t) => [t.missing_root,t.root.source_ids,t.root.sources])]);
  if (signature !== liveSignature) {
    const list = $("#live-messages");
    const focusedID = document.activeElement?.dataset.messageId;
    const nearBottom = list.scrollHeight - list.scrollTop - list.clientHeight < 80;
    const remembered = rememberedSources();
    const previousCount = list.querySelectorAll("input").length;
    list.replaceChildren(...(state.messages.length ? state.messages.map((m) => el("label", {class: selected.has(sourceKey(m)) ? "message-row selected" : "message-row"},
      el("input", {type: "checkbox", "data-message-id": sourceKey(m), "aria-label": `Select message from ${m.author}: ${m.text}`, checked: selected.has(sourceKey(m))}),
      el("span", {class: m.author === state.nick ? "message-avatar you" : "message-avatar"}, m.author[0]?.toUpperCase()),
      el("span", {},
        el("span", {class: "message-meta"}, el("span", {class: "message-author"}, m.author), el("time", {class: "message-time", datetime: m.time}, clock(m.time)), remembered.has(sourceKey(m)) ? el("span", {class: "message-origin"}, "remembered") : null, m.origin === "phone-simulator" ? el("span", {class: "message-origin"}, "phone reply") : null),
        el("span", {class: "message-text"}, m.text)))) : [el("p", {class: "empty-note"}, "The room is ready. Write a message below to start a conversation.")]));
    if (focusedID) [...list.querySelectorAll("input")].find((el) => el.dataset.messageId === focusedID)?.focus({preventScroll: true});
    if (nearBottom && !selected.size) list.scrollTop = list.scrollHeight;
    if (liveSignature && state.messages.length > previousCount) {
      $("#activity-status").textContent = `${state.messages.length - previousCount} new message(s) in the live room.`;
    }
    liveSignature = signature;
  }
  $("#selection-count").textContent = selected.size ? `${selected.size} of 12 messages selected` : "Select messages worth keeping";
  $(".selection-bar").classList.toggle("has-selection", selected.size > 0);
  updateControls();
}
function bodyParts(root) {
  const marker = "\n\n--- Context from #build-room ---\n";
  const at = root.body.lastIndexOf(marker);
  return at < 0 ? {decision: root.body, context: ""} : {decision: root.body.slice(0, at), context: root.body.slice(at + marker.length)};
}
function replyNodes(replies) {
  return (replies || []).map((reply) => el("article", {class: "reply-item"}, el("div", {class: "message-meta"}, el("span", {class: "message-author"}, reply.author), el("span", {class: "message-origin"}, reply.origin === "phone-simulator" ? "phone simulator" : reply.origin), el("time", {class: "message-time"}, clock(reply.time))), el("p", {}, reply.body), attachmentCards(reply)));
}
function filteredThreads() {
  if (!state) return [];
  const query = currentFilter.trim().toLowerCase();
  return state.threads.filter((t) => `${t.root.subject} ${t.root.body} ${(t.replies || []).map((r) => r.body).join(" ")}`.toLowerCase().includes(query));
}
function setActive(id) {
  if (id === activeID && $("#reply-form").dataset.threadId === id) return;
  cancelMediaPreview();
  activeID = id;
  $("#reply-form").dataset.threadId = id;
  $("#reply-text").value = drafts.replies[id]?.text || "";
  showError("#reply-error");
  renderAttachmentDrafts();
  persistDrafts();
}
function renderArchive() {
  if (!state) return;
  const filtered = filteredThreads();
  if (!filtered.some((t) => t.root.id === activeID)) setActive(filtered[0]?.root.id || "");
  else setActive(activeID);
  $("#clear-search").hidden = !currentFilter;
  const thread = filtered.find((t) => t.root.id === activeID);
  $("#reply-form").hidden = !thread || thread.missing_root;
  if (thread) $("#reply-label").textContent = `Reply to “${thread.root.subject}”`;
  const activeIndex = filtered.findIndex(t => t.root.id === activeID);
  archiveVisible = Math.max(archiveVisible, activeIndex + 1);
  $("#archive-progress").hidden = !state.archive_sync?.more;
  $("#archive-progress").textContent = "More archive history is loading. Your current decisions are ready.";
  $("#load-more-decisions").hidden = filtered.length <= archiveVisible && !state.archive_sync?.more;
  $("#load-more-decisions").textContent = filtered.length > archiveVisible ? `Show more decisions (${archiveVisible} of ${filtered.length} shown)` : "Load next archive batch";
  const signature = JSON.stringify([filtered, activeID, currentFilter, archiveVisible]);
  if (signature === archiveSignature) return;
  archiveSignature = signature;
  const focusedTab = document.activeElement?.dataset.threadId;
  const focusedAction = $("#decision-content").contains(document.activeElement) ? document.activeElement.id : "";
  // Attachment buttons have no id; remember them by their data keys so a
  // redraw does not drop keyboard focus to the page.
  const focusedAttachment = !focusedAction && $("#decision-content").contains(document.activeElement)
    ? ["data-media-preview", "data-recording-play"].map((name) => [name, document.activeElement.getAttribute(name)]).find(([, value]) => value)
    : null;
  const articleAttr = focusedAttachment?.[0] === "data-recording-play" ? "data-recording-article" : "data-media-article";
  const focusedArticle = focusedAttachment ? document.activeElement.getAttribute(articleAttr) : null;
  const openDetails = [...$("#decision-content").querySelectorAll("details")].map((el) => el.open);
  const previousThread = $("#decision-content").dataset.threadId;
  $("#decision-tabs").replaceChildren(...filtered.slice(0, archiveVisible).map((t) => el("button", {type: "button", class: t.root.id === activeID ? "decision-tab active" : "decision-tab", "data-thread-id": t.root.id, "aria-pressed": t.root.id === activeID}, t.root.subject)));
  if (focusedTab) [...$("#decision-tabs").children].find((el) => el.dataset.threadId === focusedTab)?.focus({preventScroll: true});
  if (!thread) {
    $("#decision-content").replaceChildren(...(currentFilter ? [el("p", {class: "empty-note"}, "No decisions match that search. Clear the search to see all decisions.")] : archiveEmpty.map((n) => n.cloneNode(true))));
    return;
  }
  if (thread.missing_root) {
    $("#decision-content").replaceChildren(el("article", {class: "decision-card"}, el("p", {class: "eyebrow"}, "ORIGINAL ARTICLE UNAVAILABLE"), el("h3", {}, thread.root.subject), el("p", {}, thread.root.body), el("p", {class: "form-hint"}, "Replying and sharing will become available when the original article is received."), el("pre", {}, thread.root.id), replyNodes(thread.replies)));
    return;
  }
  const root = thread.root, parts = bodyParts(root), url = encodeURIComponent(root.id);
  $("#decision-content").dataset.threadId = root.id;
  $("#decision-content").replaceChildren(el("article", {class: "decision-card"},
    el("p", {class: "eyebrow"}, `SAVED DECISION · ${clock(root.time)}`),
    el("h3", {tabindex: "-1"}, root.subject),
    el("p", {class: "decision-body"}, parts.decision),
    attachmentCards(root),
    parts.context ? el("details", {class: "source-details"}, el("summary", {}, `Original conversation · ${(root.source_ids || []).length} messages`), el("pre", {}, parts.context)) : null,
    el("div", {class: "decision-actions"},
      el("button", {type: "button", class: "button secondary small", id: "handoff-button"}, `${hosted ? "Continue on phone" : "Open phone simulator"} `, el("span", {}, "↗")),
      el("button", {type: "button", class: "button secondary small", id: "telegram-handoff"}, "Send to Telegram"),
      el("a", {class: "button ghost small", href: `/api/export?id=${url}`, download: true}, "Export .md ", el("span", {}, "↓")),
      el("button", {type: "button", class: "button ghost small", id: "forget-button"}, "Remove from workspace")),
    el("details", {class: "source-details"}, el("summary", {}, "Article identity & source"), el("pre", {}, `Message-ID: ${root.id}\nNewsgroup: ${root.group}\nSources: ${(root.source_ids || []).join(", ")}\n\n${sourceIdentities(root)}`), el("a", {class: "text-button", href: `/api/article?id=${url}`, target: "_blank", rel: "noopener"}, "View the NNTP article")),
    thread.replies.length ? el("div", {class: "reply-list"}, replyNodes(thread.replies)) : null));
  if (previousThread === root.id) {
    $("#decision-content").querySelectorAll("details").forEach((el, i) => { el.open = openDetails[i] || false; });
    if (focusedAction) document.getElementById(focusedAction)?.focus({preventScroll: true});
    else if (focusedAttachment) {
      const [name, value] = focusedAttachment;
      const match = [...$("#decision-content").querySelectorAll(`[${name}]`)].find((el) => el.getAttribute(name) === value && (!focusedArticle || el.getAttribute(articleAttr) === focusedArticle));
      match?.focus({preventScroll: true});
    }
  }
  updateControls();
}
function renderGuide() {
  if (!state) return;
  $("#onboarding").hidden = guideHidden;
  $("#show-guide").setAttribute("aria-expanded", String(!guideHidden));
  $("#guide-description").textContent = state.lab ? "This local demo uses a fictional team. Choose a few sample messages, then write the decision in your own words." : "Choose the messages behind a decision, explain what the team agreed, and keep the original context attached.";
  const saved = state.threads.length > 0;
  const continued = state.threads.some((t) => t.replies.length > 0) || state.handoffs.some((h) => h.status !== "revoked");
  const steps = [saved || selected.size > 0 || Boolean(drafts.decision), saved, continued];
  ["#guide-select", "#guide-save", "#guide-continue"].forEach((id, i) => {
    $(id).classList.toggle("complete", steps[i]);
    $(id).setAttribute("aria-label", `${i + 1}. ${["Choose context", "Write the decision", "Continue the thread"][i]}${steps[i] ? ": complete" : ""}`);
  });
  $("#guide-next").textContent = continued ? "Keep exploring" : saved ? "Add your first reply" : drafts.decision || selected.size ? "Write the decision" : state.lab && state.messages.length ? "Choose sample messages" : state.messages.length ? "Choose a message" : "Write your first message";
  $("#guide-progress").textContent = continued ? "Your decision and its continuation share the same thread." : saved ? "Your decision is saved. Add an edge case or try the local phone simulator." : "Select up to 12 sources. Only a confirmed archive write is marked saved.";
}
function openResurrect() {
  if (!state || (!selected.size && !drafts.decision)) return;
  if (!drafts.decision) {
    drafts.decision = {sources: state.messages.filter((m) => selected.has(sourceKey(m))), title: "", summary: "", requestID: crypto.randomUUID()};
  }
  const draft = drafts.decision;
  $("#decision-title").value = draft.title;
  $("#decision-summary").value = draft.summary;
  $("#source-count").textContent = `${draft.sources.length} selected message${draft.sources.length === 1 ? "" : "s"} will stay attached as the original context.`;
  $("#source-preview").replaceChildren(...draft.sources.map((m) => el("p", {class: "source-preview-message"}, el("strong", {}, m.author), ` · ${clock(m.time)}`, el("br"), m.text)));
  showError("#decision-error", draft.uncertain ? "The last response was not confirmed. Retry this unchanged draft to check the result." : "");
  persistDrafts();
  updateControls();
  renderAttachmentDrafts();
  $("#resurrect-dialog").showModal();
  $("#decision-title").focus();
}
function closeDecision() {
  if (!$("#resurrect-form").dataset.busy) $("#resurrect-dialog").close();
}
function resultMessage(result, noun) {
  return result.state === "queued" ? `${noun} queued on this device. It will save when the archive reconnects.` : `${noun} saved. The original decision thread is preserved.`;
}

// Workspace data (D14): remove a decision locally, undo it, and set how long
// received chat messages are kept. Text is set with textContent or el().
async function loadWorkspaceData() {
  try {
    const [retention, hidden] = await Promise.all(["/api/settings/retention", "/api/decisions/hidden"].map(async (path) => {
      const response = await fetch(path, {headers: requestHeaders(), signal: AbortSignal.timeout(10000)});
      if (!response.ok) throw new Error("unavailable");
      return response.json();
    }));
    $("#retention-days").value = String(retention.source_retention_days);
    $("#retention-status").textContent = `${retention.journal_messages} received messages kept here · ${retention.source_retention_days ? `older than ${retention.source_retention_days} days are removed` : "kept forever"}.`;
    const list = $("#hidden-decisions");
    list.replaceChildren(...(hidden.decisions.length ? hidden.decisions.map((d) => el("li", {}, el("span", {}, d.subject), " ", el("button", {type: "button", class: "text-button", "data-restore": d.id}, "Restore"))) : [el("li", {}, "None.")]));
  } catch {
    $("#retention-status").textContent = "Workspace data is unavailable right now.";
  }
}
async function forgetDecision(id) {
  const result = await post("/api/decisions/forget", {id});
  activeID = "";
  await refresh();
  if ($("#workspace-data").open) await loadWorkspaceData();
  toast(result.warning ? `${result.notice} ${result.warning}` : result.notice, Boolean(result.warning));
  $("#decision-search").focus();
}

if (page === "app") {
  let forgetTarget = null;
  $("#decision-content").addEventListener("click", (event) => {
    if (!event.target.closest("#forget-button")) return;
    forgetTarget = activeID;
    $("#forget-dialog").showModal();
    $("#cancel-forget").focus();
  });
  $("#cancel-forget").addEventListener("click", () => $("#forget-dialog").close());
  $("#forget-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const id = forgetTarget;
    const button = $("#confirm-forget");
    button.disabled = true;
    button.textContent = "Removing…";
    try {
      $("#forget-dialog").close();
      await forgetDecision(id);
    } catch (error) {
      toast(error.message, true);
      $("#forget-button")?.focus();
    } finally {
      button.disabled = false;
      button.textContent = "Remove from workspace";
      forgetTarget = null;
    }
  });
  $("#forget-dialog").addEventListener("close", () => { if (forgetTarget) $("#forget-button")?.focus(); });
  $("#workspace-data").addEventListener("toggle", (event) => { if (event.target.open) loadWorkspaceData(); });
  $("#retention-days").addEventListener("change", async (event) => {
    try {
      await post("/api/settings/retention", {source_retention_days: Number(event.target.value)});
      await loadWorkspaceData();
      toast("Retention saved.");
    } catch (error) { toast(error.message, true); await loadWorkspaceData(); }
  });
  $("#hidden-decisions").addEventListener("click", async (event) => {
    const button = event.target.closest("[data-restore]");
    if (!button) return;
    button.disabled = true;
    try {
      await post("/api/decisions/restore", {id: button.dataset.restore});
      await refresh();
      await loadWorkspaceData();
      toast("Decision restored. Its images were deleted and stay unavailable.");
      $("#hidden-decisions button, #retention-days")?.focus();
    } catch (error) { toast(error.message, true); button.disabled = false; }
  });

  $("#message-text").addEventListener("input", (event) => { drafts.chat.text = event.target.value; persistDrafts(); });
  $("#reply-text").addEventListener("input", (event) => {
    if (activeID) { drafts.replies[activeID] ??= {}; drafts.replies[activeID].text = event.target.value; persistDrafts(); }
  });
  for (const [selector, key] of [["#decision-title", "title"], ["#decision-summary", "summary"]]) {
    $(selector).addEventListener("input", (event) => { if (drafts.decision) { drafts.decision[key] = event.target.value; persistDrafts(); } });
  }
  $("#live-messages").addEventListener("change", (event) => {
    const id = event.target.dataset.messageId;
    if (!id) return;
    if (event.target.checked && selected.size >= 12) { event.target.checked = false; toast("Choose up to 12 messages for one decision.", true); return; }
    event.target.checked ? selected.add(id) : selected.delete(id);
    persistDrafts(); renderLive(); renderGuide();
  });
  $("#decision-tabs").addEventListener("click", (event) => {
    const tab = event.target.closest("[data-thread-id]");
    if (tab) { setActive(tab.dataset.threadId); renderArchive(); openMobileThread(); }
  });
  let legacyOperation = "";
  $("#pending-status").addEventListener("click", event => { const button = event.target.closest("[data-recover-original]"); if (button) { legacyOperation=button.dataset.recoverOriginal; $("#legacy-article-file").value=""; $("#legacy-article-file").click(); } });
  $("#legacy-article-file").addEventListener("change", async event => {
    const file=event.target.files[0]; if (!file) return;
    try { if (file.size>128*1024) throw new Error("Recovery file is too large."); const draft=JSON.parse(await file.text()); await post("/api/operations/recover",{operation_id:legacyOperation,draft}); toast("Original article verified. Recovery resumed."); await refresh(); }
    catch (error) { toast(error.message,true); }
  });
  $("#decision-search").addEventListener("input", (event) => { currentFilter = event.target.value; archiveVisible = 50; renderArchive(); });
  $("#load-more-decisions").addEventListener("click", async () => {
    const button = $("#load-more-decisions"); button.disabled = true;
    try { archiveVisible += 50; if (state.archive_sync?.more) { await post("/api/refresh",{}); await refresh(); } renderArchive(); }
    catch (error) { toast(error.message,true); } finally { button.disabled = false; }
  });
  const clearSearch = () => { currentFilter = ""; $("#decision-search").value = ""; renderArchive(); $("#decision-search").focus(); };
  $("#clear-search").addEventListener("click", clearSearch);
  $("#decision-search").addEventListener("keydown", (event) => { if (event.key === "Escape") { event.preventDefault(); clearSearch(); } });
  $("#resurrect-button").addEventListener("click", openResurrect);
  $("#cancel-resurrect").addEventListener("click", closeDecision);
  $("#resurrect-dialog").addEventListener("cancel", (event) => { if ($("#resurrect-form").dataset.busy) event.preventDefault(); });
  $("#resurrect-dialog").addEventListener("close", () => {
    persistDrafts(); renderLive();
    if (!$("#resurrect-button").disabled) $("#resurrect-button").focus();
    else $("#decision-content h3")?.focus();
  });
  $("#discard-decision").addEventListener("click", () => { drafts.decision = null; persistDrafts(); closeDecision(); });
  $("#resurrect-form").addEventListener("submit", (event) => {
    event.preventDefault();
    busyForm(event.target, "#decision-error", async () => {
      const draft = drafts.decision;
      validateText(draft.title, 120, "Title"); validateText(draft.summary, 4000, "Decision");
      const result = await submitDraft("/api/resurrect", {...sourcePayload(draft), title: draft.title, summary: draft.summary, ...(draft.attachments?.length ? {attachment_ids: draft.attachments.map(a => a.asset_id).sort()} : {})}, draft, "operation_id");
      drafts.decision = null; selected.clear(); currentFilter = ""; $("#decision-search").value = "";
      setActive(result.id); persistDrafts(); $("#resurrect-dialog").close();
      await refresh();
      if (result.state !== "queued") { openMobileThread(); $("#decision-content h3")?.focus(); }
      toast(resultMessage(result, "Decision"));
    });
  });
  $("#message-form").addEventListener("submit", (event) => {
    event.preventDefault();
    busyForm(event.target, "#message-error", async () => {
      const text = $("#message-text").value;
      validateText(text, 360, "Message");
      await submitDraft("/api/messages", {text}, drafts.chat);
      drafts.chat = {text: ""}; $("#message-text").value = ""; persistDrafts();
      await refresh(); $("#message-text").focus();
    });
  });
  $("#pending-status").addEventListener("click", async (event) => {
    const button = event.target.closest("[data-retry-operation]");
    if (!button) return;
    button.disabled = true;
    try {
      const result = await post("/api/operations/retry", {operation_id: button.dataset.retryOperation});
      await refresh(); toast(resultMessage(result, "Draft"));
    } catch (error) { toast(error.message, true); } finally { button.disabled = false; }
  });
  $("#reply-form").addEventListener("submit", (event) => {
    event.preventDefault();
    const threadID = activeID;
    busyForm(event.target, "#reply-error", async () => {
      const text = $("#reply-text").value;
      validateText(text, 4000, "Reply");
      const draft = drafts.replies[threadID] ??= {text};
      const result = await submitDraft("/api/replies", {thread_id: threadID, text, ...(draft.attachments?.length ? {attachment_ids: draft.attachments.map(a => a.asset_id).sort()} : {})}, draft);
      delete drafts.replies[threadID];
      renderAttachmentDrafts();
      if (activeID === threadID) $("#reply-text").value = "";
      persistDrafts(); await refresh(); toast(resultMessage(result, "Reply"));
    });
  });
  $("#decision-content").addEventListener("click", async (event) => {
    const button = event.target.closest("#handoff-button");
    if (!button) return;
    const threadID = activeID;
    button.disabled = true;
    try {
      const handoff = await post("/api/handoff", {thread_id: threadID});
      currentHandoff = handoff.id;
      $("#phone-frame").hidden = hosted;
      $("#device-link-panel").hidden = !hosted;
      $("#phone-dialog-title").textContent = hosted ? "CONTINUE ON YOUR PHONE" : "LOCAL PHONE SIMULATOR";
      $("#close-phone").setAttribute("aria-label", hosted ? "Close phone handoff" : "Close phone simulator");
      $("#phone-dialog-hint").textContent = hosted ? "The link is exchanged for a four-hour session. End the handoff to revoke access immediately." : "Local simulator. External messaging is not connected.";
      if (hosted) {
        const link = await post("/api/device-links", {ticket_id: handoff.id});
        $("#device-link").value = link.url;
      } else $("#phone-frame").src = `/phone?ticket=${encodeURIComponent(handoff.id)}`;
      $("#phone-dialog").showModal();
      await refresh();
    } catch (error) { toast(error.message, true); } finally { button.disabled = false; }
  });
  $("#close-phone").addEventListener("click", () => $("#phone-dialog").close());
  $("#copy-device-link").addEventListener("click", async () => {
    try { await navigator.clipboard.writeText($("#device-link").value); toast("Phone link copied. It can be used once."); }
    catch { $("#device-link").select(); toast("Select and copy the phone link."); }
  });
  $("#end-device-link").addEventListener("click", async () => {
    try { await post("/api/handoff/revoke", {ticket_id: currentHandoff}); $("#phone-dialog").close(); await refresh(); }
    catch (error) { toast(error.message, true); }
  });
  $("#sign-out").addEventListener("click", async () => {
    try { persistDrafts(); await post("/api/logout", {}); location.assign("/login"); }
    catch (error) { toast(error.message, true); }
  });
  $("#phone-dialog").addEventListener("close", () => { $("#phone-frame").removeAttribute("src"); $("#handoff-button")?.focus(); refresh(); });
  $("#toggle-log").addEventListener("click", () => {
    const log = $("#protocol-log"); log.hidden = !log.hidden;
    $("#toggle-log").setAttribute("aria-expanded", String(!log.hidden));
    if (!log.hidden) log.scrollIntoView({block: "nearest"});
  });
  $("#hide-guide").addEventListener("click", () => { guideHidden = true; writeStorage(localStorage, guideKey, true); renderGuide(); $("#show-guide").focus(); });
  $("#show-guide").addEventListener("click", () => { guideHidden = false; writeStorage(localStorage, guideKey, false); renderGuide(); $("#onboarding").scrollIntoView({block: "nearest"}); $("#guide-next").focus(); });
  $("#guide-next").addEventListener("click", () => {
    if (state.threads.some((t) => t.replies.length) || state.handoffs.some((h) => h.status !== "revoked")) { $("#hide-guide").click(); return; }
    if (state.threads.length) { currentFilter = ""; $("#decision-search").value = ""; renderArchive(); openMobileThread(); $("#reply-text").focus(); return; }
    if (selected.size || drafts.decision) { openResurrect(); return; }
    const candidates = state.lab ? state.messages.filter((m) => m.origin === "sample").slice(0, 3) : state.messages.slice(0, 1);
    if (candidates.length) { selected = new Set(candidates.map(sourceKey)); persistDrafts(); renderLive(); renderGuide(); $("#resurrect-button").focus(); }
    else $("#message-text").focus();
  });
  document.addEventListener("keydown", (event) => {
    if (event.ctrlKey || event.metaKey || event.altKey || $("dialog[open]") || event.target.closest('input:not([type="checkbox"]),textarea,select,[contenteditable="true"]')) return;
    if (event.key === "c") { event.preventDefault(); $("#message-text").focus(); }
    if (event.key === "r") { event.preventDefault(); openResurrect(); }
    if (event.key === "/") { event.preventDefault(); closeMobileThread(false); $("#decision-search").focus(); }
    if (event.key === "j" || event.key === "k") {
      const boxes = [...document.querySelectorAll("[data-message-id]")];
      const next = Math.min(boxes.length - 1, Math.max(0, boxes.indexOf(document.activeElement) + (event.key === "j" ? 1 : -1)));
      boxes[next]?.focus(); event.preventDefault();
    }
    if ((event.key === "[" || event.key === "]") && state) {
      const threads = filteredThreads();
      if (threads.length) {
        const at = threads.findIndex((t) => t.root.id === activeID);
        setActive(threads[(at + (event.key === "]" ? 1 : -1) + threads.length) % threads.length].root.id);
        renderArchive(); event.preventDefault();
      }
    }
  });
}

function renderPhone() {
  const thread = !phoneEnded && state?.thread;
  $("#phone-form").hidden = !thread;
  $("#revoke-handoff").hidden = !thread;
  if (!thread) {
    cancelMediaPreview("This handoff has ended. The preview is closed to new access.");
    unmountPhoneRecordings();
    $("#phone-context").replaceChildren(el("p", {class: "empty-note"}, "This handoff has ended or expired. Start another from the workspace."));
    $("#phone-proof").textContent = "Your saved decision stays in the archive.";
    updateControls();
    return;
  }
  const signature = JSON.stringify(thread);
  if (signature !== phoneSignature) {
    phoneSignature = signature;
    $("#phone-context").replaceChildren(el("p", {class: "eyebrow"}, `SAVED DECISION · ${clock(thread.root.time)}`), el("h2", {}, thread.root.subject), el("p", {class: "decision-body"}, bodyParts(thread.root).decision), ...attachmentCards(thread.root), ...replyNodes(thread.replies));
  }
  mountPhoneRecordings();
  updateControls();
}
if (page === "phone") {
  $("#phone-text").addEventListener("input", (event) => { drafts.phone.text = event.target.value; persistDrafts(); });
  $("#phone-form").addEventListener("submit", (event) => {
    event.preventDefault();
    busyForm(event.target, "#phone-error", async () => {
      const text = $("#phone-text").value;
      validateText(text, 4000, "Reply");
      const result = await submitDraft("/api/handoff/reply", {ticket_id: ticketID, text}, drafts.phone);
      drafts.phone = {text: ""}; $("#phone-text").value = ""; persistDrafts(); await refresh();
      $("#phone-proof").textContent = resultMessage(result, "Reply");
    });
  });
  $("#revoke-handoff").addEventListener("click", async () => {
    $("#revoke-handoff").disabled = true;
    try { await post("/api/handoff/revoke", {ticket_id: ticketID}); await refresh(); }
    catch (error) { toast(error.message, true); }
    finally { $("#revoke-handoff").disabled = false; }
  });
}
if (page === "app" || page === "phone") {
  updateControls();
  refresh();
  const events = page === "app" ? new EventSource("/api/events") : null;
  if (events) {
    events.addEventListener("changed", refresh);
    events.onopen = refresh;
    events.onerror = () => { gatewayOnline = false; cancelMediaPreview("Preview cancelled while reconnecting."); showConnectivity(); };
  }
  const poll = setInterval(refresh, page === "phone" ? 3000 : 30000);
  window.addEventListener("online", refresh);
  window.addEventListener("offline", () => { gatewayOnline = false; cancelMediaPreview("Preview cancelled while offline."); showConnectivity(); });
  window.addEventListener("pagehide", () => { persistDrafts(); events?.close(); clearInterval(poll); });
}
