"use strict";

let mediaController, mediaObjectURL = "", mediaSource, mediaArticle = "", mediaAsset = "";
let uploadController, uploadTarget;
const imageTypes = ["image/png", "image/jpeg", "image/gif"];
const mediaSize = bytes => bytes >= 1048576 ? `${(bytes / 1048576).toFixed(1)} MiB` : `${Math.ceil(bytes / 1024)} KiB`;

const recordingClock = ms => { const s = Math.floor(Math.max(0, Number(ms) || 0) / 1000); return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`; };
const recordingLine = ref => `Terminal recording · ${ref.alt_text} · ${recordingClock(ref.duration_ms)} · ${ref.cols}x${ref.rows}`;

// A recording is never an image: the card has no image preview or download.
// The phone page gets caption and duration and an empty host, which
// mountPhoneRecordings (mobile.js) fills with a player.
function recordingCard(article, ref) {
  const label = `Terminal recording: ${esc(ref.alt_text)}`;
  if (ref.unavailable) return `<section class="attachment-card recording-card" aria-label="${label}"><strong>Terminal recording no longer available</strong><p>${esc(ref.alt_text)}</p><code class="recording-hash">SHA-256: ${esc(ref.hash)}</code></section>`;
  if (page === "phone") return `<section class="attachment-card recording-card" aria-label="${label}"><strong>Terminal recording · ${esc(ref.alt_text)} · ${recordingClock(ref.duration_ms)}</strong><div class="rec-host" data-rec-article="${esc(article.id)}" data-rec-asset="${esc(ref.asset_id)}"></div></section>`;
  return `<section class="attachment-card recording-card" aria-label="${label}"><strong>${esc(recordingLine(ref))}</strong><div class="attachment-actions"><button type="button" class="button secondary small" data-recording-play="${esc(ref.asset_id)}" data-recording-article="${esc(article.id)}" aria-label="Play recording: ${esc(ref.alt_text)}">Play</button></div><code class="recording-hash">SHA-256: ${esc(ref.hash)}</code></section>`;
}

function attachmentCards(article) {
  const warning = article.media_warning ? '<p class="form-hint">Some attachment metadata was invalid. The decision text is intact.</p>' : "";
  return warning + (article.attachments || []).map(ref => ref.kind === "terminal-recording" ? recordingCard(article, ref) : `<section class="attachment-card" aria-label="Attachment: ${esc(ref.filename)}"><strong>${esc(ref.filename)}</strong><p>${esc(ref.alt_text)}</p><span class="form-hint">${esc(ref.mime_type)} · ${mediaSize(ref.bytes)} · ${ref.width} × ${ref.height}${ref.mime_type === "image/gif" ? " · First frame only" : ""}</span><div class="attachment-actions"><button type="button" class="button secondary small" data-media-preview="${esc(ref.asset_id)}" data-media-article="${esc(article.id)}" ${imageTypes.includes(ref.mime_type) ? "" : "disabled"}>Preview image</button><a class="button ghost small" href="${esc(mediaURL(article.id, ref.asset_id, true))}" download>Open authorized original</a></div><details><summary>Alt text and integrity</summary><p>${esc(ref.alt_text)}</p><code>SHA-256: ${esc(ref.hash)}</code><p>${esc(ref.scope)} · ${esc(ref.author_id)}</p></details></section>`).join("");
}

function mediaURL(article, asset, original = false) {
  const query = new URLSearchParams({article, asset});
  if (page === "phone") query.set("ticket", ticketID);
  return `/api/${page === "phone" ? "handoff/" : ""}media/${original ? "original" : "preview"}?${query}`;
}

function cancelMediaPreview(message = "") {
  mediaController?.abort(); mediaController = null;
  if (mediaObjectURL) URL.revokeObjectURL(mediaObjectURL);
  mediaObjectURL = "";
  const img = document.querySelector("#media-image");
  if (img) { img.hidden = true; img.removeAttribute("src"); }
  const dialog = document.querySelector("#media-dialog");
  if (dialog?.open) {
    if (message) { document.querySelector("#media-status").textContent = message; dialog.removeAttribute("aria-busy"); }
    else dialog.close();
  }
}

function reconcileMediaPreview() {
  if (!document.querySelector("#media-dialog")?.open) return;
  const threads = page === "phone" ? (phoneEnded ? [] : [state?.thread]) : state?.threads || [];
  const articles = threads.filter(Boolean).flatMap(t => [t.root, ...(t.replies || [])]);
  if (!articles.some(a => a.id === mediaArticle && a.attachments?.some(ref => ref.asset_id === mediaAsset))) cancelMediaPreview("This attachment is no longer available in this thread.");
}

async function openMediaPreview(button) {
  cancelMediaPreview();
  mediaSource = button;
  mediaArticle = button.dataset.mediaArticle;
  mediaAsset = button.dataset.mediaPreview;
  const card = button.closest(".attachment-card");
  const dialog = $("#media-dialog");
  $("#media-title").textContent = card.querySelector("strong").textContent;
  $("#media-image").alt = card.querySelector("p").textContent;
  $("#media-status").textContent = "Loading a bounded, still image preview…";
  dialog.setAttribute("aria-busy", "true"); dialog.showModal();
  const controller = new AbortController(); mediaController = controller;
  try {
    const response = await fetch(mediaURL(mediaArticle, mediaAsset), {headers: requestHeaders(), signal: AbortSignal.any([controller.signal, AbortSignal.timeout(3500)])});
    if (!response.ok) throw new Error((await response.json()).error || "Image preview unavailable.");
    const blob = await response.blob();
    if (controller.signal.aborted || mediaController !== controller || !dialog.open) return;
    mediaObjectURL = URL.createObjectURL(blob);
    $("#media-image").src = mediaObjectURL; $("#media-image").hidden = false;
    $("#media-status").textContent = "Still image preview. Close to return to the thread.";
  } catch (error) {
    if (mediaController === controller && !controller.signal.aborted) $("#media-status").textContent = error.name === "TimeoutError" ? "Preview timed out. Close and retry when the image is available." : error.message;
  } finally { if (mediaController === controller) dialog.removeAttribute("aria-busy"); }
}

function renderAttachmentDrafts() {
  if (typeof page === "undefined" || page !== "app") return;
  for (const [kind, draft] of [["decision", drafts.decision], ["reply", drafts.replies[activeID]]]) {
    const region = document.querySelector(`#${kind}-attachments`);
    if (!region) continue;
    const locked = Boolean(draft?.uncertain) || Boolean(region.closest("form")?.dataset.busy);
    const html = (draft?.attachments || []).map(ref => `<p class="draft-attachment"><span>${ref.kind === "terminal-recording" ? esc(recordingLine(ref)) : `${esc(ref.filename)} · ${mediaSize(ref.bytes)}<br>${esc(ref.alt_text)}`}</span><button type="button" class="text-button" data-remove-attachment="${esc(ref.asset_id)}" data-attachment-kind="${kind}" aria-label="Remove ${ref.kind === "terminal-recording" ? "recording" : "image"}: ${esc(ref.alt_text)}" ${locked ? "disabled" : ""}>Remove</button></p>`).join("");
    if (region.innerHTML !== html) region.innerHTML = html;
    const add = document.querySelector(`[data-add-attachment="${kind}"]`);
    if (add) add.disabled = locked || (draft?.attachments?.length || 0) >= 10;
    const addRecording = document.querySelector(`[data-add-recording="${kind}"]`);
    if (addRecording) addRecording.disabled = locked || (draft?.attachments?.length || 0) >= 10;
  }
}

function openAttachmentUpload(kind, button) {
  const draft = kind === "decision" ? drafts.decision : (drafts.replies[activeID] ??= {text: $("#reply-text").value});
  if (!draft || draft.uncertain || button.closest("form")?.dataset.busy || (draft.attachments?.length || 0) >= 10) return;
  uploadTarget = {draft, button};
  $("#attachment-file").value = ""; $("#attachment-alt").value = "";
  $("#attachment-status").textContent = "PNG, JPEG or GIF · Up to 10 MiB and 16 megapixels. GIF previews show the first frame.";
  $("#attachment-upload").disabled = false;
  $("#attachment-dialog").showModal(); $("#attachment-file").focus();
}

document.addEventListener("DOMContentLoaded", () => {
  if (!["app", "phone"].includes(page)) return;
  document.body.insertAdjacentHTML("beforeend", `<dialog id="media-dialog" class="media-dialog" aria-labelledby="media-title"><div class="dialog-top"><h2 id="media-title">Image preview</h2><button type="button" class="icon-button" id="close-media" aria-label="Close image preview">×</button></div><p id="media-status" role="status"></p><img id="media-image" alt="" hidden><button type="button" id="cancel-media" class="button secondary">Cancel / close preview</button></dialog>`);
  document.addEventListener("click", event => {
    const preview = event.target.closest("[data-media-preview]");
    if (preview) openMediaPreview(preview);
    const add = event.target.closest("[data-add-attachment]");
    if (add) openAttachmentUpload(add.dataset.addAttachment, add);
    const remove = event.target.closest("[data-remove-attachment]");
    if (remove) {
      const draft = remove.dataset.attachmentKind === "decision" ? drafts.decision : drafts.replies[activeID];
      if (draft && !draft.uncertain && !remove.closest("form")?.dataset.busy) { draft.attachments = draft.attachments.filter(a => a.asset_id !== remove.dataset.removeAttachment); persistDrafts(); renderAttachmentDrafts(); }
    }
  });
  for (const id of ["#close-media", "#cancel-media"]) $(id).addEventListener("click", () => cancelMediaPreview());
  $("#media-dialog").addEventListener("close", () => {
    cancelMediaPreview();
    if (mediaSource?.isConnected) mediaSource.focus({preventScroll: true});
    else document.querySelector(`[data-media-article="${CSS.escape(mediaArticle)}"][data-media-preview="${CSS.escape(mediaAsset)}"]`)?.focus({preventScroll: true});
  });
  window.addEventListener("resize", () => cancelMediaPreview("Preview cancelled after resizing. Close and reopen to fit the new view."));
  window.addEventListener("pagehide", () => { cancelMediaPreview(); uploadController?.abort(); });
  if (page !== "app") return;
  $("#attachment-dialog").addEventListener("close", () => { uploadController?.abort(); uploadController = null; uploadTarget?.button?.focus(); });
  $("#cancel-attachment").addEventListener("click", () => $("#attachment-dialog").close());
  $("#attachment-form").addEventListener("submit", async event => {
    event.preventDefault();
    if (uploadController) return;
    const file = $("#attachment-file").files[0], alt = $("#attachment-alt").value;
    if (!file) return;
    try {
      validateText(alt, 240, "Alt text");
      if (file.size > 10 * 1024 * 1024) throw new Error("Image exceeds 10 MiB.");
      if (file.type && !imageTypes.includes(file.type)) throw new Error("Choose a PNG, JPEG or GIF image.");
      const controller = new AbortController(); uploadController = controller;
      const target = uploadTarget;
      $("#attachment-upload").disabled = true; $("#attachment-status").textContent = "Uploading and verifying image… Cancel keeps your written draft.";
      const query = new URLSearchParams({filename: file.name, alt});
      const response = await fetch(`/api/media?${query}`, {method: "POST", headers: {...requestHeaders(), "Content-Type": file.type || "application/octet-stream"}, body: file, signal: AbortSignal.any([controller.signal, AbortSignal.timeout(4000)])});
      const ref = await response.json();
      if (!response.ok) throw new Error(ref.error || "Image could not be added.");
      if (controller.signal.aborted || !$("#attachment-dialog").open) return;
      target.draft.attachments ??= []; target.draft.attachments.push(ref);
      persistDrafts(); renderAttachmentDrafts(); $("#attachment-dialog").close();
    } catch (error) {
      $("#attachment-status").textContent = error.name === "TimeoutError" ? "Upload timed out. Your written draft is kept; try again." : error.message;
    } finally { uploadController = null; $("#attachment-upload").disabled = false; }
  });
});
