"use strict";

// Terminal frame renderer, shared by the recording player (recording.js) and
// the live viewer page (watch.js). Captured text reaches the page only through
// textContent. Elements are made with document.createElement, class names come
// from a fixed list, and colors are class numbers 0-15 or rgb() built from
// integers checked to be 0-255.

const RECORDING_ATTRS = ["bold", "faint", "italic", "underline", "reverse"];
const RECORDING_CUBE = [0, 95, 135, 175, 215, 255];
const RECORDING_MAX_TEXT = 4096;

const isByte = (v) => Number.isInteger(v) && v >= 0 && v <= 255;

// Returns {cls} for the 16 theme colors, {css} for other colors, or null.
function recordingColor(c) {
  if (!c || typeof c !== "object") return null;
  if (c.kind === "16" || c.kind === "256") {
    const i = c.index;
    if (!isByte(i)) return null;
    if (i < 16) return {cls: String(i)};
    if (i < 232) {
      const n = i - 16;
      return {css: `rgb(${RECORDING_CUBE[Math.floor(n / 36)]},${RECORDING_CUBE[Math.floor(n / 6) % 6]},${RECORDING_CUBE[n % 6]})`};
    }
    const gray = 8 + (i - 232) * 10;
    return {css: `rgb(${gray},${gray},${gray})`};
  }
  if (c.kind === "rgb" && isByte(c.r) && isByte(c.g) && isByte(c.b)) return {css: `rgb(${c.r},${c.g},${c.b})`};
  return null;
}

function validFrame(f) {
  return f && typeof f === "object" && Number.isInteger(f.ms) && Array.isArray(f.lines) && f.lines.length <= 100 &&
    f.lines.every((line) => Array.isArray(line) && line.length <= 400 && line.every((s) => s && typeof s.text === "string" && s.text.length <= RECORDING_MAX_TEXT));
}

function recordingSpanNode(span) {
  const classes = [];
  const attrs = Array.isArray(span.attrs) ? span.attrs.filter((a) => RECORDING_ATTRS.includes(a)) : [];
  for (const a of attrs) classes.push(`rec-${a}`);
  let fg = recordingColor(span.fg), bg = recordingColor(span.bg);
  if (attrs.includes("reverse")) {
    const was = fg;
    fg = bg || {cls: "ink"};
    bg = was || {cls: "text"};
  }
  const style = {};
  for (const [name, color, prop] of [["fg", fg, "color"], ["bg", bg, "backgroundColor"]]) {
    if (!color) continue;
    if (color.cls) classes.push(`rec-${name}-${color.cls}`);
    else style[prop] = color.css;
  }
  if (!classes.length && !Object.keys(style).length) return document.createTextNode(span.text);
  const node = document.createElement("span");
  node.textContent = span.text;
  if (classes.length) node.className = classes.join(" ");
  Object.assign(node.style, style);
  return node;
}

function drawRecordingFrame(pre, frame, textOnly) {
  if (textOnly) {
    pre.textContent = frame.lines.map((line) => line.map((s) => s.text).join("")).join("\n");
    return;
  }
  const nodes = [];
  frame.lines.forEach((line, i) => {
    if (i) nodes.push(document.createTextNode("\n"));
    for (const span of line) nodes.push(recordingSpanNode(span));
  });
  pre.replaceChildren(...nodes);
}
