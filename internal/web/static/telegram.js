"use strict";
let telegramState, telegramThread = "", telegramSignature = "", telegramBusy = false, telegramReturnFocus;
let telegramClockOffset = 0;
function pairingMessage(s) {
  const remaining = Math.max(0, Math.ceil((Date.parse(s.pairing_expires) - Date.now() - telegramClockOffset) / 1000));
  const countdown = Number.isFinite(remaining) ? ` ${Math.floor(remaining / 60)}:${String(remaining % 60).padStart(2, "0")} remaining.` : "";
  if (["waiting", "awaiting_confirmation"].includes(s.pairing_state) && !remaining) return "Pairing expired. Create a fresh one-use link.";
  if (s.pairing_state === "waiting") return "Waiting for Telegram. Open the link and press Start." + countdown;
  if (s.pairing_state === "awaiting_confirmation") return "Awaiting your confirmation. Check the account and destination below." + countdown;
  if (s.pairing_state === "expired") return "Pairing expired. Create a fresh one-use link.";
  if (s.account) return `Paired with @${s.bot}. ${s.pending_updates || 0} replies awaiting processing.`;
  return `Bot @${s.bot} is ready. Pair your own Telegram account to continue.`;
}
function updatePairingClock() {
  if (!telegramState?.enabled) return;
  $("#telegram-status").textContent = pairingMessage(telegramState) + (telegramState.notice ? " " + telegramState.notice : "");
  const expired = ["waiting", "awaiting_confirmation"].includes(telegramState.pairing_state) && Date.parse(telegramState.pairing_expires) <= Date.now() + telegramClockOffset;
  if (expired || telegramState.pairing_state === "expired" || telegramState.account) $("#telegram-pair-link").hidden = true;
  $("#telegram-confirm").disabled = telegramBusy || expired;
  if (expired) $("#telegram-pair").hidden = false;
}
const telegramAccount = a => `${a.username ? "@"+a.username : a.name} (user ${a.user_id}, private chat ${a.chat_id})`;
async function telegramGet(path) {
  const response = await fetch(path,{headers:requestHeaders(),signal:AbortSignal.timeout(12000)});
  if (!response.ok) throw new Error("Telegram status could not be loaded. Reopen this panel to retry.");
  return response.json();
}
async function renderTelegram() {
  telegramState = await telegramGet("/api/telegram/status");
  const s = telegramState;
  if (s.server_time) telegramClockOffset = Date.parse(s.server_time) - Date.now();
  $("#telegram-status").textContent = s.enabled ? pairingMessage(s) : "Telegram is not connected.";
  $("#telegram-setup").hidden = s.enabled;
  $("#telegram-pair").hidden = !s.enabled || Boolean(s.account) || Boolean(s.pending);
  $("#telegram-confirm").hidden = !s.pending;
  $("#telegram-disconnect").hidden = !s.account && !s.pending;
  $("#telegram-destination").textContent = s.account ? `Destination: ${telegramAccount(s.account)}` : s.pending ? `Confirm that this is your account: ${telegramAccount(s.pending)}` : "No account is paired. Nothing is shared until you confirm the destination and send a decision.";
  $("#telegram-send").hidden = !s.account || !telegramThread;
  updatePairingClock();
  const deliveries = (s.deliveries || []).filter(d => !telegramThread || d.root_id === telegramThread);
  const previous = deliveries.find(d => d.root_id === telegramThread && d.state !== "revoked");
  $("#telegram-send").disabled = telegramBusy || Boolean(previous);
  $("#telegram-send").textContent = previous ? "Decision already submitted · see delivery below" : "Send this decision";
  const signature = JSON.stringify(deliveries);
  if (signature !== telegramSignature) {
    telegramSignature = signature;
    const labels = {uncertain: "Delivery uncertain", failed: "Delivery failed", sent: "Delivered", posting: "Sending", revoked: "Handoff ended", queued: "Waiting to send"};
    $("#telegram-deliveries").replaceChildren(...deliveries.map(d => el("article", {class: "telegram-delivery"},
      el("p", {}, el("strong", {}, labels[d.state] || d.state), ` · ${d.text.split("\n")[0]}`),
      d.state === "uncertain" ? [el("p", {}, "Telegram may have accepted this message. Check the bot chat first."), el("label", {}, el("input", {type: "checkbox", "data-duplicate": d.id}), " I accept that retrying could send a duplicate.")] : null,
      ["failed", "uncertain"].includes(d.state) ? el("button", {type: "button", class: "button secondary", "data-telegram-retry": d.id}, "Retry delivery") : null,
      d.state !== "revoked" ? el("button", {type: "button", class: "text-button", "data-telegram-revoke": d.ticket_id}, "End this handoff") : null)));
  }
}
async function telegramAction(action) {
  if (telegramBusy) return;
  telegramBusy = true; showError("#telegram-error");
  for (const button of $("#telegram-dialog").querySelectorAll("button")) button.disabled = true;
  try { await action(); await renderTelegram(); } catch (error) { showError("#telegram-error",error.message); }
  finally { telegramBusy = false; for (const button of $("#telegram-dialog").querySelectorAll("button")) button.disabled = false; updatePairingClock(); if (telegramState?.deliveries?.some(d => d.root_id === telegramThread && d.state !== "revoked")) $("#telegram-send").disabled = true; }
}
async function openTelegram(thread, source) {
  telegramThread = thread; telegramReturnFocus = source.id; telegramSignature = "";
  $("#telegram-preview").hidden = !thread; $("#telegram-scope").hidden = !thread;
  $("#telegram-dialog").showModal();
  await telegramAction(async () => { if (thread) $("#telegram-preview").textContent = (await telegramGet(`/api/telegram/preview?id=${encodeURIComponent(thread)}`)).text; });
}
$("#telegram-settings").addEventListener("click",event => openTelegram("",event.currentTarget));
$("#decision-content").addEventListener("click",event => { const button = event.target.closest("#telegram-handoff"); if (button) openTelegram(activeID,button); });
$("#close-telegram").addEventListener("click",()=>$("#telegram-dialog").close());
$("#telegram-dialog").addEventListener("close",()=>document.getElementById(telegramReturnFocus)?.focus());
$("#telegram-pair").addEventListener("click",()=>telegramAction(async()=>{
  const value = await post("/api/telegram/pair",{});
  $("#telegram-pair-link").replaceChildren(el("a", {href: value.url, target: "_blank", rel: "noopener noreferrer"}, `Open @${telegramState.bot} and press Start`), ". Then confirm the destination here. The countdown above shows when this one-use link expires.");
  $("#telegram-pair-link").hidden = false;
}));
$("#telegram-confirm").addEventListener("click",()=>telegramAction(async()=>{ await post("/api/telegram/confirm",{id:telegramState.pending.id}); $("#telegram-pair-link").hidden = true; }));
$("#telegram-disconnect").addEventListener("click",()=>telegramAction(()=>post("/api/telegram/disconnect",{})));
$("#telegram-send").addEventListener("click",()=>telegramAction(async()=>{
  const key = `spindle:telegram:${state.workspace_id}:${telegramThread}`;
  let requestID = readStorage(sessionStorage,key,"");
  if (!requestID || telegramState.deliveries?.some(d => d.id === requestID && d.state === "revoked")) { requestID=crypto.randomUUID(); writeStorage(sessionStorage,key,requestID); }
  await post("/api/telegram/send",{thread_id:telegramThread,request_id:requestID});
}));
$("#telegram-deliveries").addEventListener("click",event=>{
  const retry = event.target.closest("[data-telegram-retry]");
  const revoke = event.target.closest("[data-telegram-revoke]");
  if (retry) telegramAction(()=>post("/api/telegram/retry",{id:retry.dataset.telegramRetry,allow_duplicate:$("#telegram-deliveries").querySelector(`[data-duplicate="${CSS.escape(retry.dataset.telegramRetry)}"]`)?.checked || false}));
  if (revoke) telegramAction(()=>post("/api/handoff/revoke",{ticket_id:revoke.dataset.telegramRevoke}));
});
const telegramPoll = setInterval(()=>{ if ($("#telegram-dialog").open && !telegramBusy) renderTelegram().catch(error=>showError("#telegram-error",error.message)); },3000);
const telegramCountdown = setInterval(() => { if ($("#telegram-dialog").open) updatePairingClock(); }, 1000);
window.addEventListener("pagehide",()=>{ clearInterval(telegramPoll); clearInterval(telegramCountdown); });
