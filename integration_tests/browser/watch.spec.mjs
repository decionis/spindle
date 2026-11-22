import AxeBuilder from "@axe-core/playwright";
import {mkdtemp, rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {test, expect} from "./fixtures.mjs";
import {freePort, startGateway} from "./gateway.mjs";

// T15: the viewer page. Every test starts its own gateway (the appURL fixture),
// makes a share and links through the owner routes, and posts output to it.

const H = {"X-Spindle-Client": "1"};
const api = (appURL, path) => new URL(path, appURL).href;

async function startShare(page, appURL, size = {cols: 80, rows: 24}) {
  const response = await page.request.post(api(appURL, "/api/shares"), {headers: H, data: size});
  expect(response.status(), await response.text()).toBe(201);
  return (await response.json()).id;
}
async function makeLink(page, appURL, id) {
  const response = await page.request.post(api(appURL, `/api/shares/${id}/links`), {headers: H, data: {}});
  expect(response.status(), await response.text()).toBe(200);
  return (await response.json()).url;
}
async function send(page, appURL, id, text) {
  const response = await page.request.post(api(appURL, `/api/shares/${id}/output`), {
    headers: {...H, "Content-Type": "application/octet-stream"},
    data: Buffer.from(text),
  });
  expect(response.status(), await response.text()).toBe(204);
}
async function stop(page, appURL, id, reason) {
  const response = await page.request.post(api(appURL, `/api/shares/${id}/stop`), {headers: H, data: reason ? {reason} : {}});
  expect(response.status(), await response.text()).toBe(200);
}
// Redeems a link the way a viewer's browser would, without a page.
async function redeem(page, appURL, link) {
  const code = new URLSearchParams(new URL(link).hash.slice(1)).get("code");
  return page.request.post(api(appURL, "/api/share-session"), {headers: H, data: {code}});
}

const status = (page) => page.locator("#watch-status");
const notice = (page) => page.locator("#watch-notice");
const screen = (page) => page.locator("#watch-screen");

// A running share with one viewer who has seen the first screen.
async function watching(page, appURL, size) {
  const id = await startShare(page, appURL, size);
  const link = await makeLink(page, appURL, id);
  await page.goto(link);
  await expect(status(page)).toContainText("Watching live");
  return {id, link};
}

function frameEvent(ms, text) {
  return `data: ${JSON.stringify({elapsed_ms: ms, frame: {ms, cols: 80, rows: 24, lines: [[{text}]]}})}\n\n`;
}

test("the code is removed from the address bar before the exchange, and the exchange carries it", async ({page, appURL}) => {
  await page.addInitScript(() => {
    window.__order = [];
    const replace = history.replaceState.bind(history);
    history.replaceState = (...args) => { window.__order.push(`replaceState:${location.hash}`); return replace(...args); };
    const fetchOriginal = window.fetch.bind(window);
    window.fetch = (input, ...rest) => { window.__order.push(`fetch:${typeof input === "string" ? input : input.url}:${location.hash}`); return fetchOriginal(input, ...rest); };
  });
  const id = await startShare(page, appURL);
  const link = await makeLink(page, appURL, id);
  const code = new URLSearchParams(new URL(link).hash.slice(1)).get("code");
  expect(code).toMatch(/^[0-9a-f]{20,}$/);
  const seen = [];
  await page.route("**/api/share-session", async (route) => {
    seen.push({url: page.url(), body: route.request().postDataJSON()});
    await route.continue();
  });
  await page.goto(link);
  await expect(status(page)).toContainText("Watching live");
  expect(seen).toHaveLength(1);
  expect(seen[0].body).toEqual({code});
  expect(seen[0].url).not.toContain("code");
  expect(seen[0].url).not.toContain("#");
  const order = await page.evaluate(() => window.__order);
  const replaced = order.findIndex((e) => e.startsWith("replaceState"));
  const exchanged = order.findIndex((e) => e.includes("/api/share-session"));
  expect(replaced, order.join(" | ")).toBeGreaterThanOrEqual(0);
  expect(replaced).toBeLessThan(exchanged);
  expect(order[exchanged].endsWith(":")).toBe(true); // no fragment when the request started
  expect(page.url()).not.toContain("code");
  expect(await page.evaluate(() => location.hash)).toBe("");
});

test("a page opened without a code says so and calls nothing", async ({page, appURL}) => {
  const calls = [];
  page.on("request", (r) => { if (r.url().includes("/api/")) calls.push(r.url()); });
  await page.goto(api(appURL, "/watch"));
  await expect(status(page)).toHaveText(/needs a viewing link/);
  expect(calls).toEqual([]);
});

test("frames show live text and the status line does not change per frame", async ({page, appURL}) => {
  const {id} = await watching(page, appURL);
  await send(page, appURL, id, "first line\r\n");
  await expect(screen(page)).toContainText("first line");
  await page.evaluate(() => {
    window.__mutations = 0;
    new MutationObserver((list) => { window.__mutations += list.length; }).observe(document.querySelector("#watch-live"), {childList: true, characterData: true, subtree: true});
  });
  for (let i = 0; i < 12; i++) {
    await send(page, appURL, id, `tick ${i}\r\n`);
    await page.waitForTimeout(70);
  }
  await expect(screen(page)).toContainText("tick 11");
  expect(await page.evaluate(() => window.__mutations)).toBe(0);
  // The screen itself is not a live region.
  expect(await screen(page).evaluate((el) => el.closest("[aria-live]"))).toBeNull();
});

test("hostile output creates no script, img or link and runs nothing", async ({page, appURL}) => {
  const {id} = await watching(page, appURL);
  await send(page, appURL, id, [
    "<script>window.__x = 1</script>\r\n",
    "<img src=x onerror=\"window.__x = 2\">\r\n",
    "<a href=\"javascript:window.__x=3\">click</a>\r\n",
    "\x1b]52;c;ZXZpbA==\x07copy-attempt\r\n",
    "\x1b]8;;https://evil.example/\x07linked text\x1b]8;;\x07\r\n",
    "\x1b]8;;javascript:window.__x=4\x1b\\osc8 two\x1b]8;;\x1b\\\r\n",
  ].join(""));
  await expect(screen(page)).toContainText("linked text");
  await expect(screen(page)).toContainText("<script>window.__x = 1</script>"); // shown as text
  await expect(page.locator("#watch-screen script, #watch-screen img, #watch-screen a, #watch-screen iframe")).toHaveCount(0);
  await expect(page.locator("img, a")).toHaveCount(0);
  expect(await page.evaluate(() => [...document.scripts].filter((s) => !s.src).length)).toBe(0);
  expect(await screen(page).evaluate((el) => el.innerHTML)).not.toContain("evil.example");
  expect(await page.evaluate(() => window.__x)).toBeUndefined();
  // Every element in the screen is a span with allowlisted classes.
  const odd = await screen(page).evaluate((el) => [...el.querySelectorAll("*")].filter((n) => n.tagName !== "SPAN" || [...n.classList].some((c) => !/^rec-(bold|faint|italic|underline|fg-\d+|bg-\d+|fg-ink|fg-text)$/.test(c))).map((n) => n.outerHTML));
  expect(odd).toEqual([]);
});

test("the page says when you joined, as mm:ss from the first frame", async ({page, appURL}) => {
  const id = await startShare(page, appURL);
  await send(page, appURL, id, "early\r\n");
  await page.waitForTimeout(3300);
  await page.goto(await makeLink(page, appURL, id));
  await expect(status(page)).toHaveText(/^Watching live · joined at 00:0[2-9]$/);
});

test("a viewer who fell behind is told, in the live region", async ({page, appURL}) => {
  const id = await startShare(page, appURL);
  const link = await makeLink(page, appURL, id);
  let served = false;
  await page.route("**/api/shares/*/watch", async (route) => {
    if (served) return route.continue();
    served = true;
    await route.fulfill({
      status: 200,
      headers: {"Content-Type": "text/event-stream", "Cache-Control": "no-store"},
      body: frameEvent(1000, "before") + `data: ${JSON.stringify({elapsed_ms: 2000, skipped: true})}\n\n` + frameEvent(2500, "current"),
    });
  });
  await page.goto(link);
  await expect(screen(page)).toContainText("current");
  await expect(notice(page)).toHaveText("You were behind; skipped to the current screen.");
  expect(await page.locator("#watch-live").getAttribute("aria-live")).toBe("polite");
  expect(await notice(page).evaluate((el) => !!el.closest("#watch-live"))).toBe(true);
  await expect(page.locator("[aria-live]")).toHaveCount(1);
});

test("when the share ends the viewer reads the real reason within about a second, and does not reconnect", async ({page, appURL}) => {
  const {id} = await watching(page, appURL);
  const streams = [];
  page.on("request", (r) => { if (r.url().includes("/watch") && r.url().includes("/api/")) streams.push(r.url()); });
  const began = Date.now();
  await stop(page, appURL, id, "exited");
  await expect(status(page)).toHaveText("The command exited. This share has ended.", {timeout: 1500});
  expect(Date.now() - began).toBeLessThan(1500);
  await page.waitForTimeout(3000); // the first retry would be due by now
  await expect(status(page)).toHaveText("The command exited. This share has ended.");
  expect(streams).toEqual([]);
});

for (const [reason, text] of [
  [undefined, "The owner stopped sharing."],
  ["time_limit", "The 5-minute limit was reached."],
  ["lost", "The connection to the gateway was lost."],
  ["behind", "Sharing could not keep up."],
]) {
  test(`ended shows "${text}"`, async ({page, appURL}) => {
    const {id} = await watching(page, appURL);
    await stop(page, appURL, id, reason);
    await expect(status(page)).toHaveText(`${text} This share has ended.`, {timeout: 2000});
  });
}

test.describe("refusals", () => {
  test("already used", async ({page, appURL}) => {
    const id = await startShare(page, appURL);
    const link = await makeLink(page, appURL, id);
    expect((await redeem(page, appURL, link)).status()).toBe(200);
    await page.goto(link);
    await expect(status(page)).toHaveText("This viewing link was already used. Each link works once. Ask the owner for a new one.");
  });
  test("unknown", async ({page, appURL}) => {
    await startShare(page, appURL);
    await page.goto(api(appURL, "/watch#code=" + "0123456789abcdef".repeat(2)));
    await expect(status(page)).toHaveText("This viewing link is not valid. Check that you copied all of it.");
  });
  test("share ended", async ({page, appURL}) => {
    const id = await startShare(page, appURL);
    const link = await makeLink(page, appURL, id);
    await stop(page, appURL, id);
    await page.goto(link);
    await expect(status(page)).toHaveText("This share has ended.");
  });
  test("share full", async ({page, appURL}) => {
    const id = await startShare(page, appURL);
    for (let i = 0; i < 5; i++) expect((await redeem(page, appURL, await makeLink(page, appURL, id))).status()).toBe(200);
    await page.goto(await makeLink(page, appURL, id));
    await expect(status(page)).toHaveText("This share is full: 5 viewers at most. Your link was not used up. Open it again later.");
  });
  // N8: the real gateway, started with a 3 s link lifetime (the fixture's
  // -link-ttl, a test-only Config field). Nothing is injected.
  test("expired, from the real gateway", async ({page}) => {
    const gateway = await startGateway({linkTTL: "3s"});
    try {
      const id = await startShare(page, gateway.url);
      const link = await makeLink(page, gateway.url, id);
      const fresh = await makeLink(page, gateway.url, id);
      await page.goto(fresh); // inside the lifetime it works
      await expect(status(page)).toContainText("Watching live");
      await page.waitForTimeout(3300);
      let expired = 0;
      page.on("response", (r) => { if (r.url().endsWith("/api/share-session") && r.status() === 410) expired++; });
      await page.goto("about:blank"); // a fragment-only change would not reload the page
      await page.goto(link);
      await expect(status(page)).toHaveText("This viewing link has expired. Ask the owner for a new one.");
      expect(expired).toBe(1);
      await expect(page.locator("#watch-screen")).toHaveText("");
    } finally { await gateway.stop(); }
  });
  test("too many attempts names the wait (reply injected)", async ({page, appURL}) => {
    await page.route("**/api/share-session", (route) => route.fulfill({status: 429, headers: {"Retry-After": "42"}, json: {error: "Too many attempts", reason: "rate_limited"}}));
    await page.goto(api(appURL, "/watch#code=abc123"));
    await expect(status(page)).toHaveText("Too many attempts. Wait 42 seconds, then open the link again.");
  });
  test("a refusal opens no stream", async ({page, appURL}) => {
    const streams = [];
    page.on("request", (r) => { if (r.url().includes("/watch") && r.url().includes("/api/")) streams.push(r.url()); });
    await page.goto(api(appURL, "/watch#code=" + "ab".repeat(16)));
    await expect(status(page)).toContainText("not valid");
    expect(streams).toEqual([]);
  });
});

test("after the gateway drops the stream the viewer rejoins and does not claim missed output", async ({page, appURL}) => {
  const {id} = await watching(page, appURL);
  await send(page, appURL, id, "before the drop\r\n");
  await expect(screen(page)).toContainText("before the drop");
  // The gateway closes a viewer's stream when the same session opens another.
  await page.evaluate((shareID) => new Promise((resolve) => {
    const other = new EventSource(`/api/shares/${shareID}/watch`);
    other.onopen = () => { other.close(); resolve(); };
  }), id);
  await expect(status(page)).toHaveText(/^Rejoined at \d\d:\d\d\./, {timeout: 6000});
  const text = await status(page).textContent();
  expect(text).toContain("not replayed");
  expect(text).not.toMatch(/missed output (is|was) shown|caught up/i);
  await send(page, appURL, id, "after the rejoin\r\n");
  await expect(screen(page)).toContainText("after the rejoin");
});

test("a stream that cannot be reopened ends in a plain message after about 30 seconds", async ({page, appURL}) => {
  test.setTimeout(80000);
  const id = await startShare(page, appURL);
  const link = await makeLink(page, appURL, id);
  let streams = 0;
  await page.route("**/api/shares/*/watch", (route) => { streams++; return route.abort("connectionrefused"); });
  const began = Date.now();
  await page.goto(link);
  await expect(status(page)).toHaveText(/Reconnecting/, {timeout: 5000});
  await expect(status(page)).toHaveText(/Could not reconnect to this share/, {timeout: 45000});
  const took = Date.now() - began;
  expect(took).toBeGreaterThan(25000);
  expect(took).toBeLessThan(40000);
  expect(streams).toBeGreaterThanOrEqual(4);
  const settled = streams;
  await page.waitForTimeout(3000);
  expect(streams).toBe(settled);
});

test("Text only removes styling and keeps the text", async ({page, appURL}) => {
  const {id} = await watching(page, appURL);
  await send(page, appURL, id, "\x1b[31mred words\x1b[0m and plain\r\n");
  await expect(screen(page).locator("span.rec-fg-1")).toHaveText("red words");
  const toggle = page.getByRole("button", {name: "Text only"});
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-pressed", "true");
  await expect(screen(page).locator("*")).toHaveCount(0);
  await expect(screen(page)).toContainText("red words and plain");
  await send(page, appURL, id, "more text\r\n");
  await expect(screen(page)).toContainText("more text");
  await expect(screen(page).locator("*")).toHaveCount(0); // still text only for new frames
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await expect(screen(page).locator("span.rec-fg-1")).toHaveText("red words");
});

test("nothing typed on the page reaches the share, and focus stays on the page's own controls", async ({page, appURL}) => {
  const {id} = await watching(page, appURL);
  expect(await page.locator("input, textarea, select, [contenteditable]").count()).toBe(0);
  const requests = [];
  page.on("request", (r) => requests.push(`${r.method()} ${new URL(r.url()).pathname}`));
  const kinds = new Set();
  for (let i = 0; i < 8; i++) {
    await page.keyboard.press("Tab");
    kinds.add(await page.evaluate(() => { const a = document.activeElement; return a === document.body ? "body" : a.id === "watch-screen" ? "screen" : a.tagName; }));
  }
  expect([...kinds].filter((k) => !["BUTTON", "screen", "body"].includes(k))).toEqual([]);
  await screen(page).focus();
  await page.keyboard.type("rm -rf / && echo typed-by-viewer");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Control+c");
  await page.waitForTimeout(500);
  expect(requests.filter((r) => r.startsWith("POST") || r.includes("/output") || r.includes("/input"))).toEqual([]);
  await send(page, appURL, id, "owner output\r\n");
  await expect(screen(page)).toContainText("owner output");
  expect(await screen(page).textContent()).not.toContain("typed-by-viewer");
});

test("controls are at least 44 px and the page does not overflow at 390 and 1280 px", async ({page, appURL}) => {
  const {id} = await watching(page, appURL, {cols: 200, rows: 60});
  const wide = "W".repeat(198);
  await send(page, appURL, id, Array.from({length: 58}, (_, i) => `${i}`.padStart(2, "0") + wide).join("\r\n"));
  await expect(screen(page)).toContainText("57WWWW");
  for (const width of [390, 1280]) {
    await page.setViewportSize({width, height: 800});
    const m = await page.evaluate(() => {
      const box = document.querySelector("#watch-screen");
      return {
        doc: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        body: document.body.scrollWidth - document.body.clientWidth,
        boxScrolls: box.scrollWidth > box.clientWidth,
        boxHeight: box.getBoundingClientRect().height,
        small: [...document.querySelectorAll("button, [tabindex]")].map((e) => { const r = e.getBoundingClientRect(); return {id: e.id || e.textContent, w: r.width, h: r.height}; }).filter((r) => r.w < 44 || r.h < 44),
        buttons: document.querySelectorAll("button").length,
      };
    });
    expect(m.doc, `document overflow at ${width}`).toBeLessThanOrEqual(0);
    expect(m.body, `body overflow at ${width}`).toBeLessThanOrEqual(0);
    expect(m.small, `small targets at ${width}`).toEqual([]);
    expect(m.buttons).toBeGreaterThan(0);
    expect(m.boxScrolls, `a 200-column frame scrolls inside its box at ${width}`).toBe(true);
    expect(m.boxHeight).toBeLessThanOrEqual(800);
  }
});

test("reduced motion: nothing on the page animates", async ({page, appURL}) => {
  await page.emulateMedia({reducedMotion: "reduce"});
  const {id} = await watching(page, appURL);
  await send(page, appURL, id, "still\r\n");
  await expect(screen(page)).toContainText("still");
  expect(await page.evaluate(() => matchMedia("(prefers-reduced-motion: reduce)").matches)).toBe(true);
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0);
  const moving = await page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => { const s = getComputedStyle(e); return parseFloat(s.transitionDuration) > 0 || parseFloat(s.animationDuration) > 0; }).length);
  expect(moving).toBe(0);
  expect(await page.evaluate(() => getComputedStyle(document.documentElement).scrollBehavior)).toBe("auto");
});

test("the page passes an automated accessibility check while watching, after the end and when refused", async ({page, appURL}) => {
  const audit = async () => {
    const result = await new AxeBuilder({page}).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
    expect(result.violations.map((v) => ({id: v.id, impact: v.impact, nodes: v.nodes.map((n) => n.target)}))).toEqual([]);
  };
  const {id} = await watching(page, appURL);
  await send(page, appURL, id, "\x1b[1;31mred\x1b[0m \x1b[44mblue\x1b[0m plain\r\n");
  await expect(screen(page)).toContainText("red");
  await audit();
  await page.setViewportSize({width: 390, height: 844});
  await audit();
  await stop(page, appURL, id, "exited");
  await expect(status(page)).toContainText("This share has ended.");
  await audit();
  await page.goto("about:blank"); // a fragment-only change would not reload the page
  await page.goto(api(appURL, "/watch#code=" + "cd".repeat(16)));
  await expect(status(page)).toContainText("not valid");
  await audit();
});

// N2: share state is in memory. A viewer whose gateway restarted reads why.
test("after a gateway restart the viewer reads that the share has ended", async ({page}) => {
  test.setTimeout(60000);
  const data = await mkdtemp(join(tmpdir(), "spindle-restart-"));
  const port = await freePort();
  let gateway = await startGateway({port, data});
  try {
    const appURL = gateway.url;
    const id = await startShare(page, appURL);
    await page.goto(await makeLink(page, appURL, id));
    await expect(status(page)).toContainText("Watching live");
    await gateway.stop();
    await expect(status(page)).toHaveText("Connection lost. Reconnecting…", {timeout: 5000});
    gateway = await startGateway({port, data}); // same address, same data folder
    await expect(status(page)).toHaveText("The gateway restarted; this share has ended.", {timeout: 30000});
    // The whole live region, as a reader sees it: the reason once, no 403 text, no retry notice.
    expect((await page.locator("#watch-live").innerText()).trim()).toBe("The gateway restarted; this share has ended.");
    expect(await page.locator("body").innerText()).not.toMatch(/403|open the viewing link again|Reconnecting/);
    const streams = [];
    page.on("request", (r) => { if (r.url().includes("/watch") && r.url().includes("/api/")) streams.push(r.url()); });
    await page.waitForTimeout(3000); // the first retry would be due by now
    expect(streams).toEqual([]);
  } finally {
    await gateway.stop();
    await rm(data, {recursive: true, force: true});
  }
});
