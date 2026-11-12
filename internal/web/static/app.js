"use strict";
const $ = (s) => document.querySelector(s);
const page = document.body.dataset.page;
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]));
const clock = (s) => new Date(s).toLocaleTimeString([], {hour:"2-digit", minute:"2-digit"});
let state, selected = new Set(), activeID = "", currentFilter = "", liveSignature = "", archiveSignature = "", fetchSequence = 0, appliedSequence = 0;
let toastTimer;
function toast(text, bad = false) {
  const el = $("#toast"); if (!el) return;
  el.textContent = text; el.hidden = false; el.classList.toggle("error", bad);
  clearTimeout(toastTimer); toastTimer = setTimeout(() => { el.hidden = true; }, bad ? 9000 : 4500);
}
async function post(path, body) {
  const res = await fetch(path, {method:"POST", headers:{"Content-Type":"application/json", "X-Spindle-Client":"1"}, body:JSON.stringify(body)});
  const result = await res.json(); if (!res.ok) throw new Error(result.error || "The action could not be completed."); return result;
}
async function refresh() {
  const seq = ++fetchSequence;
  const response = await fetch("/api/state"); if (!response.ok) throw new Error("Workspace unavailable");
  const data = await response.json(); if (seq < appliedSequence) return; appliedSequence = seq; state = data;
  if (page === "app") renderApp(); if (page === "phone") renderPhone();
  if (page === "landing" && state.messages.length) {
    $("#landing-messages").innerHTML = state.messages.filter(m => m.origin === "sample").slice(0, 3).map(m => `<p><b>${esc(m.author)}</b> ${esc(m.text)}</p>`).join("");
  }
}
function status(id, online, name) { const e = $(id); e.className = `connection ${online ? "online" : "offline"}`; e.textContent = `${name} ${online ? "connected" : "offline"}`; }
function renderApp() {
  status("#irc-status", state.irc_online, "IRC"); status("#nntp-status", state.nntp_online, "NNTP");
  $("#notice").textContent = state.notice; $("#notice").hidden = !state.notice;
  const badge = $(".live-badge"); badge.innerHTML = state.irc_online ? '<span class="status-dot"></span> LIVE' : 'OFFLINE';
  $("#message-form button").disabled = !state.irc_online;
  $("#side-count").textContent = state.threads.length; $("#archive-count").textContent = String(state.threads.length).padStart(2,"0");
  selected = new Set([...selected].filter(id => state.messages.some(m => m.id === id)));
  renderLive(); renderArchive();
  $("#trace-lines").innerHTML = state.trace.slice(-14).map(t => `<div class="trace-line"><span>${esc(clock(t.time))}</span><span class="protocol ${t.protocol.toLowerCase()}">${esc(t.protocol)}</span><span class="detail">${t.direction === "out" ? "→" : "←"} ${esc(t.detail)}</span></div>`).join("");
}
function renderLive() {
  const sig = JSON.stringify([state.messages, [...selected], state.threads.map(t => t.root.source_ids)]);
  if (sig !== liveSignature) {
    liveSignature = sig; const list = $("#live-messages");
    const oldFocus = document.activeElement?.dataset.messageId;
    const nearBottom = list.scrollHeight - list.scrollTop - list.clientHeight < 80;
    const remembered = new Set(state.threads.flatMap(t => t.root.source_ids || []));
    list.innerHTML = state.messages.map(m => `<label class="message-row ${selected.has(m.id) ? "selected" : ""}"><input type="checkbox" data-message-id="${esc(m.id)}" aria-label="Select message from ${esc(m.author)}: ${esc(m.text)}" ${selected.has(m.id) ? "checked" : ""}><span class="message-avatar ${["sol","you"].includes(m.author) ? m.author : ""}">${esc(m.author[0]?.toUpperCase())}</span><span><span class="message-meta"><span class="message-author">${esc(m.author)}</span><time class="message-time" datetime="${esc(m.time)}">${esc(clock(m.time))}</time>${remembered.has(m.id) ? '<span class="message-origin">remembered</span>' : ""}${m.origin === "phone-simulator" ? '<span class="message-origin">phone reply</span>' : ""}</span><span class="message-text">${esc(m.text)}</span></span></label>`).join("") || '<p class="empty-note">The room is ready. Start a conversation.</p>';
    if (oldFocus) [...list.querySelectorAll("input")].find(e => e.dataset.messageId === oldFocus)?.focus({preventScroll:true});
    if (nearBottom && !selected.size) list.scrollTop = list.scrollHeight;
  }
  $("#selection-count").textContent = selected.size ? `${selected.size} message${selected.size === 1 ? "" : "s"} selected` : "Select messages worth keeping";
  $(".selection-bar").classList.toggle("has-selection", selected.size > 0);
  $("#resurrect-button").disabled = !selected.size || !state.nntp_online;
}
function bodyParts(root) { const split = root.body.split("\n\n--- Context from "); return {decision:split[0], context:split.length > 1 ? split.slice(1).join("\n\n--- Context from ").replace(/^[^\n]*---\n/, "") : ""}; }
function repliesHTML(replies) { return (replies || []).map(r => `<article class="reply-item"><div class="message-meta"><span class="message-author">${esc(r.author)}</span><span class="message-origin">${r.origin === "phone-simulator" ? "phone simulator" : esc(r.origin)}</span><time class="message-time">${esc(clock(r.time))}</time></div><p>${esc(r.body)}</p></article>`).join(""); }
function renderArchive() {
  if (state.threads.length && !state.threads.some(t => t.root.id === activeID)) activeID = state.threads[0].root.id;
  const sig = JSON.stringify([state.threads, activeID, currentFilter]); if (sig === archiveSignature) return; archiveSignature = sig;
  const filtered = state.threads.filter(t => `${t.root.subject} ${t.root.body} ${t.replies.map(r => r.body).join(" ")}`.toLowerCase().includes(currentFilter.toLowerCase()));
  $("#decision-tabs").innerHTML = filtered.map(t => `<button type="button" class="decision-tab ${t.root.id === activeID ? "active" : ""}" data-thread-id="${esc(t.root.id)}" aria-pressed="${t.root.id === activeID}">${esc(t.root.subject)}</button>`).join("");
  if (currentFilter && !filtered.length) { $("#decision-content").innerHTML = '<p class="empty-note">No decisions match that search.</p>'; $("#reply-form").hidden = true; return; }
  if (currentFilter && filtered.length && !filtered.some(t => t.root.id === activeID)) activeID = filtered[0].root.id;
  const thread = state.threads.find(t => t.root.id === activeID);
  $("#reply-form").hidden = !thread;
  if (!thread) return;
  const root = thread.root, parts = bodyParts(root), url = encodeURIComponent(root.id);
  $("#decision-content").innerHTML = `<article class="decision-card"><p class="eyebrow">✳ RESURRECTED · ${esc(clock(root.time))}</p><h3>${esc(root.subject)}</h3><p class="decision-body">${esc(parts.decision)}</p>${parts.context ? `<details class="source-details"><summary>Original conversation · ${(root.source_ids || []).length} messages</summary><pre>${esc(parts.context)}</pre></details>` : ""}<div class="decision-actions"><button type="button" class="button secondary small" id="handoff-button">Continue on phone <span>↗</span></button><a class="button ghost small" href="/api/export?id=${url}" download>Export .md <span>↓</span></a></div><details class="source-details"><summary>Article identity &amp; source</summary><pre>Message-ID: ${esc(root.id)}\nNewsgroup: ${esc(root.group)}\nSources: ${esc((root.source_ids || []).join(", "))}</pre><a class="text-button" href="/api/article?id=${url}" target="_blank" rel="noopener">View the NNTP article</a></details>${thread.replies.length ? `<div class="reply-list">${repliesHTML(thread.replies)}</div>` : ""}</article>`;
}
function openResurrect() {
  if (!selected.size || !state.nntp_online) return;
  const samples = state.messages.filter(m => selected.has(m.id));
  const fixture = samples.every(m => m.origin === "sample") && samples.some(m => m.text.includes("idempotency"));
  $("#decision-title").value = fixture ? "Keep deploy retries idempotent" : "";
  $("#decision-summary").value = fixture ? "Retry each deploy job at most three times, with exponential backoff and the same idempotency key. Reusing the key prevents an acknowledgement timeout from triggering a second deployment." : "";
  $("#source-count").textContent = `${selected.size} selected messages will stay attached as the original context.`;
  $("#resurrect-dialog").showModal(); $("#decision-title").focus();
}
async function busyForm(form, action) {
  if (form.dataset.busy) return; form.dataset.busy = "1";
  const button = form.querySelector('button[type="submit"]'); if (button) button.disabled = true;
  try { await action(); } catch (error) { toast(error.message, true); } finally { delete form.dataset.busy; if (button) button.disabled = false; }
}
function formRequestID(form, payload) {
  const fingerprint = JSON.stringify(payload);
  if (form.dataset.payload !== fingerprint) { form.dataset.payload = fingerprint; form.dataset.requestId = crypto.randomUUID(); }
  return form.dataset.requestId;
}
function resetRequest(form) { delete form.dataset.payload; delete form.dataset.requestId; }
if (page === "app") {
  $("#live-messages").addEventListener("change", e => { const id = e.target.dataset.messageId; if (!id) return; if (e.target.checked && selected.size >= 12) { e.target.checked = false; toast("Choose up to 12 messages for one decision.", true); return; } e.target.checked ? selected.add(id) : selected.delete(id); renderLive(); });
  $("#decision-tabs").addEventListener("click", e => { const el = e.target.closest("[data-thread-id]"); if (el) { activeID = el.dataset.threadId; renderArchive(); } });
  $("#decision-search").addEventListener("input", e => { currentFilter = e.target.value; renderArchive(); });
  $("#resurrect-button").addEventListener("click", openResurrect);
  $("#cancel-resurrect").addEventListener("click", () => $("#resurrect-dialog").close());
  $("#resurrect-form").addEventListener("submit", e => { e.preventDefault(); busyForm(e.target, async () => { const operation_id = formRequestID(e.target, {type:"resurrect", ids:[...selected].sort().join("\x00")}); const article = await post("/api/resurrect", {operation_id, message_ids:[...selected], title:$("#decision-title").value, summary:$("#decision-summary").value}); activeID = article.id; selected.clear(); currentFilter = ""; $("#decision-search").value = ""; $("#resurrect-dialog").close(); await refresh(); toast("Decision saved. Its original conversation is attached."); }); });
  $("#message-form").addEventListener("submit", e => { e.preventDefault(); busyForm(e.target, async () => { const text = $("#message-text").value, request_id = formRequestID(e.target, {text}); await post("/api/messages", {text, request_id}); $("#message-text").value = ""; resetRequest(e.target); await refresh(); $("#message-text").focus(); }); });
  $("#reply-form").addEventListener("submit", e => { e.preventDefault(); busyForm(e.target, async () => { const data = {thread_id:activeID, text:$("#reply-text").value}; await post("/api/replies", {...data, request_id:formRequestID(e.target,data)}); $("#reply-text").value = ""; resetRequest(e.target); await refresh(); toast("Reply saved in the same decision thread."); }); });
  $("#decision-content").addEventListener("click", async e => { const button = e.target.closest("#handoff-button"); if (!button) return; button.disabled = true; try { const handoff = await post("/api/handoff", {thread_id:activeID}); $("#phone-frame").src = `/phone?ticket=${encodeURIComponent(handoff.id)}`; $("#phone-dialog").showModal(); } catch(err) { toast(err.message,true); } finally { button.disabled = false; } });
  $("#close-phone").addEventListener("click", () => $("#phone-dialog").close());
  $("#phone-dialog").addEventListener("close", () => { $("#phone-frame").removeAttribute("src"); refresh().catch(() => {}); });
  $("#toggle-log").addEventListener("click", () => { const log = $("#protocol-log"); log.hidden = !log.hidden; $("#toggle-log").setAttribute("aria-expanded", String(!log.hidden)); if (!log.hidden) log.scrollIntoView({block:"nearest"}); });
  document.addEventListener("keydown", e => {
    if (e.ctrlKey || e.metaKey || e.altKey || $("dialog[open]") || e.target.matches("input:not([type=checkbox]),textarea,button,select")) return;
    if (e.key === "c") { e.preventDefault(); $("#message-text").focus(); }
    if (e.key === "r") { e.preventDefault(); openResurrect(); }
    if (e.key === "j" || e.key === "k") { const boxes = [...document.querySelectorAll("[data-message-id]")]; const at = boxes.indexOf(document.activeElement); const next = Math.min(boxes.length - 1, Math.max(0, at + (e.key === "j" ? 1 : -1))); boxes[next]?.focus(); e.preventDefault(); }
    if ((e.key === "[" || e.key === "]") && state?.threads.length) { const at = state.threads.findIndex(t => t.root.id === activeID); activeID = state.threads[(at + (e.key === "]" ? 1 : -1) + state.threads.length) % state.threads.length].root.id; renderArchive(); e.preventDefault(); }
  });
}
const ticketID = new URLSearchParams(location.search).get("ticket");
let phoneSignature = "";
function renderPhone() {
  const ticket = state.handoffs.find(h => h.id === ticketID), valid = ticket && ticket.status !== "revoked" && Date.now() - new Date(ticket.time).getTime() < 86400000;
  const thread = valid && state.threads.find(t => t.root.id === ticket.thread_id);
  const sig = JSON.stringify([thread, ticket]); if (sig === phoneSignature) return; phoneSignature = sig;
  $("#phone-form").hidden = !thread; $("#revoke-handoff").hidden = !thread;
  if (!thread) { $("#phone-context").innerHTML = '<p class="empty-note">This handoff has ended or expired. Start a new one from the workspace.</p>'; $("#phone-proof").textContent = "Your saved decision stays in the archive."; return; }
  $("#phone-context").innerHTML = `<p class="eyebrow">SAVED DECISION · ${esc(clock(thread.root.time))}</p><h2>${esc(thread.root.subject)}</h2><p class="decision-body">${esc(bodyParts(thread.root).decision)}</p>${repliesHTML(thread.replies)}`;
}
if (page === "phone") {
  $("#phone-form").addEventListener("submit", e => { e.preventDefault(); busyForm(e.target, async () => { const data = {ticket_id:ticketID,text:$("#phone-text").value}; await post("/api/handoff/reply", {...data,request_id:formRequestID(e.target,data)}); $("#phone-text").value = ""; resetRequest(e.target); await refresh(); $("#phone-proof").textContent = "Saved to the same NNTP thread. Check the live room for its receipt."; }); });
  $("#revoke-handoff").addEventListener("click", async () => { try { await post("/api/handoff/revoke",{ticket_id:ticketID}); await refresh(); } catch(err) { toast(err.message,true); } });
}
refresh().catch(() => { if (page === "app") { $("#notice").hidden = false; $("#notice").textContent = "Workspace unavailable. Keep the Spindle demo running and reload."; } else toast("Workspace unavailable. Please reconnect.",true); });
if (page !== "landing") {
  const events = new EventSource("/api/events");
  events.addEventListener("changed", () => refresh().catch(() => {}));
  events.onerror = () => { if (page === "app") { $("#notice").hidden = false; $("#notice").textContent = "Reconnecting to the workspace. Your unsent text is still here."; } };
  window.addEventListener("pagehide", () => events.close());
}
