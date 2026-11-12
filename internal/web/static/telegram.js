"use strict";
let telegramState, telegramThread = "", telegramSignature = "", telegramBusy = false, telegramReturnFocus;
const telegramAccount = a => `${a.username ? "@"+a.username : a.name} (user ${a.user_id}, private chat ${a.chat_id})`;
async function telegramGet(path) {
  const response = await fetch(path,{headers:requestHeaders(),signal:AbortSignal.timeout(12000)});
  if (!response.ok) throw new Error("Telegram status could not be loaded. Reopen this panel to retry.");
  return response.json();
}
async function renderTelegram() {
  telegramState = await telegramGet("/api/telegram/status");
  const s = telegramState;
  $("#telegram-status").textContent = s.enabled ? s.notice || `Connected to @${s.bot}. ${s.pending_updates || 0} replies awaiting processing.` : "Telegram is not connected.";
  $("#telegram-setup").hidden = s.enabled;
  $("#telegram-pair").hidden = !s.enabled || Boolean(s.account) || Boolean(s.pending);
  $("#telegram-confirm").hidden = !s.pending;
  $("#telegram-disconnect").hidden = !s.account && !s.pending;
  $("#telegram-destination").textContent = s.account ? `Destination: ${telegramAccount(s.account)}` : s.pending ? `Confirm that this is your account: ${telegramAccount(s.pending)}` : "No account is paired. Nothing is shared until you confirm the destination and send a decision.";
  $("#telegram-send").hidden = !s.account || !telegramThread;
  const deliveries = (s.deliveries || []).filter(d => !telegramThread || d.root_id === telegramThread);
  const previous = deliveries.find(d => d.root_id === telegramThread && d.state !== "revoked");
  $("#telegram-send").disabled = telegramBusy || Boolean(previous);
  $("#telegram-send").textContent = previous ? "Decision already submitted · see delivery below" : "Send this decision";
  const signature = JSON.stringify(deliveries);
  if (signature !== telegramSignature) {
    telegramSignature = signature;
    $("#telegram-deliveries").innerHTML = deliveries.map(d => `<article class="telegram-delivery"><p><strong>${esc(d.state === "uncertain" ? "Delivery uncertain" : d.state)}</strong> · ${esc(d.text.split("\n")[0])}</p>${d.state === "uncertain" ? `<p>Telegram may have accepted this message. Check the bot chat first.</p><label><input type="checkbox" data-duplicate="${esc(d.id)}"> I accept that retrying could send a duplicate.</label>` : ""}${["failed","uncertain"].includes(d.state) ? `<button type="button" class="button secondary" data-telegram-retry="${esc(d.id)}">Retry delivery</button>` : ""}${d.state !== "revoked" ? `<button type="button" class="text-button" data-telegram-revoke="${esc(d.ticket_id)}">End this handoff</button>` : ""}</article>`).join("");
  }
}
async function telegramAction(action) {
  if (telegramBusy) return;
  telegramBusy = true; showError("#telegram-error");
  for (const button of $("#telegram-dialog").querySelectorAll("button")) button.disabled = true;
  try { await action(); await renderTelegram(); } catch (error) { showError("#telegram-error",error.message); }
  finally { telegramBusy = false; for (const button of $("#telegram-dialog").querySelectorAll("button")) button.disabled = false; if (telegramState?.deliveries?.some(d => d.root_id === telegramThread && d.state !== "revoked")) $("#telegram-send").disabled = true; }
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
  $("#telegram-pair-link").innerHTML = `<a href="${esc(value.url)}" target="_blank" rel="noopener noreferrer">Open @${esc(telegramState.bot)} and press Start</a>. Then confirm the destination here. This link expires in ten minutes.`;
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
window.addEventListener("pagehide",()=>clearInterval(telegramPoll));
