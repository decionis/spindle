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
  const label = `Terminal recording: ${ref.alt_text}`;
  const hash = el("code", {class: "recording-hash"}, `SHA-256: ${ref.hash}`);
  if (ref.unavailable) return el("section", {class: "attachment-card recording-card", "aria-label": label}, el("strong", {}, "Terminal recording no longer available"), el("p", {}, ref.alt_text), hash);
  if (page === "phone") return el("section", {class: "attachment-card recording-card", "aria-label": label}, el("strong", {}, `Terminal recording · ${ref.alt_text} · ${recordingClock(ref.duration_ms)}`), el("div", {class: "rec-host", "data-rec-article": article.id, "data-rec-asset": ref.asset_id}));
  return el("section", {class: "attachment-card recording-card", "aria-label": label}, el("strong", {}, recordingLine(ref)), el("div", {class: "attachment-actions"}, el("button", {type: "button", class: "button secondary small", "data-recording-play": ref.asset_id, "data-recording-article": article.id, "aria-label": `Play recording: ${ref.alt_text}`}, "Play")), hash);
}

// Returns an array of nodes (a warning and one card per attachment).
function attachmentCards(article) {
  const warning = article.media_warning ? el("p", {class: "form-hint"}, "Some attachment metadata was invalid. The decision text is intact.") : null;
  return [warning, ...(article.attachments || []).map(ref => ref.kind === "terminal-recording" ? recordingCard(article, ref) : el("section", {class: "attachment-card", "aria-label": `Attachment: ${ref.filename}`},
    el("strong", {}, ref.filename),
    el("p", {}, ref.alt_text),
    el("span", {class: "form-hint"}, `${ref.mime_type} · ${mediaSize(ref.bytes)} · ${ref.width} × ${ref.height}${ref.mime_type === "image/gif" ? " · First frame only" : ""}`),
    el("div", {class: "attachment-actions"},
      el("button", {type: "button", class: "button secondary small", "data-media-preview": ref.asset_id, "data-media-article": article.id, disabled: !imageTypes.includes(ref.mime_type)}, "Preview image"),
      el("a", {class: "button ghost small", href: mediaURL(article.id, ref.asset_id, true), download: true}, "Open authorized original")),
    el("details", {}, el("summary", {}, "Alt text and integrity"), el("p", {}, ref.alt_text), el("code", {}, `SHA-256: ${ref.hash}`), el("p", {}, `${ref.scope} · ${ref.author_id}`))))];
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
    const refs = draft?.attachments || [];
    // Redraw only when the visible data changes, so the live region is not re-announced.
    const signature = refs.length ? JSON.stringify([locked, refs.map(r => [r.kind, r.filename, r.bytes, r.alt_text, r.asset_id, r.duration_ms, r.cols, r.rows])]) : "";
    if ((region.dataset.signature || "") !== signature) {
      region.dataset.signature = signature;
      region.replaceChildren(...refs.map(ref => el("p", {class: "draft-attachment"},
        el("span", {}, ...(ref.kind === "terminal-recording" ? [recordingLine(ref)] : [`${ref.filename} · ${mediaSize(ref.bytes)}`, el("br"), ref.alt_text])),
        el("button", {type: "button", class: "text-button", "data-remove-attachment": ref.asset_id, "data-attachment-kind": kind, "aria-label": `Remove ${ref.kind === "terminal-recording" ? "recording" : "image"}: ${ref.alt_text}`, disabled: locked}, "Remove"))));
    }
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
  document.body.append(el("dialog", {id: "media-dialog", class: "media-dialog", "aria-labelledby": "media-title"},
    el("div", {class: "dialog-top"}, el("h2", {id: "media-title"}, "Image preview"), el("button", {type: "button", class: "icon-button", id: "close-media", "aria-label": "Close image preview"}, "×")),
    el("p", {id: "media-status", role: "status"}),
    el("img", {id: "media-image", alt: "", hidden: true}),
    el("button", {type: "button", id: "cancel-media", class: "button secondary"}, "Cancel / close preview")));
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
