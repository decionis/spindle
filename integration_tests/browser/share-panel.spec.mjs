import AxeBuilder from "@axe-core/playwright";
import {test, expect} from "./fixtures.mjs";

// N4: the "Live share" panel in the browser workspace. A browser cannot run a
// local command, so `spindle share` starts the share and the panel manages it:
// audience, time, viewer links, removing one viewer and stopping. These tests
// start the share through the owner routes, as `spindle share` does.

const H = {"X-Spindle-Client": "1"};
const api = (appURL, path) => new URL(path, appURL).href;
const IDLE = "Start a live share from a terminal: spindle share -- your-command";

async function startShare(page, appURL) {
  const response = await page.request.post(api(appURL, "/api/shares"), {headers: H, data: {cols: 80, rows: 24}});
  expect(response.status(), await response.text()).toBe(201);
  return (await response.json()).id;
}
async function makeLink(page, appURL, id) {
  const response = await page.request.post(api(appURL, `/api/shares/${id}/links`), {headers: H, data: {}});
  expect(response.status(), await response.text()).toBe(200);
  return (await response.json()).url;
}
async function send(page, appURL, id, text) {
  const response = await page.request.post(api(appURL, `/api/shares/${id}/output`), {headers: {...H, "Content-Type": "application/octet-stream"}, data: Buffer.from(text)});
  expect(response.status(), await response.text()).toBe(204);
}
// A second browser, as another person's, watching through a link.
async function watcher(browser, link) {
  const context = await browser.newContext({viewport: {width: 800, height: 600}});
  const viewer = await context.newPage();
  await viewer.goto(link);
  await expect(viewer.locator("#watch-status")).toContainText("Watching live");
  return {context, viewer};
}

const panel = (page) => page.locator("#share-panel");
const idle = (page) => page.locator("#share-idle");
const status = (page) => page.locator("#share-status");

async function openWorkspace(page, appURL) {
  await page.goto(appURL);
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
}

test("with no share the workspace shows one line and no panel", async ({page, appURL}) => {
  await openWorkspace(page, appURL);
  await expect(idle(page)).toHaveText(IDLE);
  await expect(idle(page)).toBeVisible();
  await expect(panel(page)).toBeHidden();
  await expect(page.getByRole("button", {name: /Create viewer link|Stop sharing/})).toHaveCount(0);
  expect(await page.locator("body").innerText()).not.toMatch(/elapsed|left\b.*share/i);
});

test("a share started from a terminal appears with audience, elapsed and remaining time, and goes away when it ends", async ({page, browser, appURL}) => {
  await openWorkspace(page, appURL);
  const id = await startShare(page, appURL);
  await expect(panel(page)).toBeVisible({timeout: 6000});
  await expect(idle(page)).toBeHidden();
  const summary = page.locator("#share-summary");
  await expect(summary).toContainText("0 watching");
  await expect(summary).toContainText(/elapsed 0[0-9]:[0-9]{2}/);
  await expect(summary).toContainText(/4[0-9]:[0-9]{2} left|0[34]:[0-9]{2} left/);
  const {context} = await watcher(browser, await makeLink(page, appURL, id));
  try {
    await expect(summary).toContainText("1 watching", {timeout: 6000});
    await expect(page.locator("#share-viewers li")).toHaveCount(1);
    await expect(page.locator("#share-viewers li").first()).toContainText(/Viewer [0-9a-f]{6}/);
    await expect(page.locator("#share-viewers li").first()).toContainText(/joined at 0\d:\d\d/);
    // Nothing that identifies the person.
    const text = await page.locator("#share-viewers").innerText();
    expect(text).not.toMatch(/\d+\.\d+\.\d+\.\d+|Mozilla|Chrome|HeadlessChrome/);
  } finally { await context.close(); }
  const stopped = await page.request.post(api(appURL, `/api/shares/${id}/stop`), {headers: H, data: {reason: "exited"}});
  expect(stopped.status()).toBe(200);
  await expect(panel(page)).toBeHidden({timeout: 6000});
  await expect(idle(page)).toHaveText(IDLE);
  await expect(status(page)).toHaveText("The live share ended.");
});

test("Create viewer link shows a one-use link that works, copies it, and returns focus", async ({page, browser, appURL, context}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"], {origin: new URL(appURL).origin});
  await openWorkspace(page, appURL);
  await startShare(page, appURL);
  await expect(panel(page)).toBeVisible({timeout: 6000});
  const opener = page.getByRole("button", {name: "Create viewer link"});
  await opener.focus();
  await page.keyboard.press("Enter");
  const dialog = page.locator("#share-link-dialog");
  await expect(dialog).toBeVisible();
  const link = page.locator("#share-link");
  await expect(link).toHaveValue(/\/watch#code=[0-9a-f]{20,}$/);
  await expect(status(page)).toContainText("Viewer link created");
  expect(await page.evaluate(() => document.activeElement.id)).not.toBe("");
  await page.getByRole("button", {name: "Copy link"}).click();
  await expect(page.locator("#share-link-status")).toHaveText("Link copied.");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(await link.inputValue());
  const value = await link.inputValue();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(opener).toBeFocused();
  // The link is a real viewing link, and it works once.
  const {context: viewerContext, viewer} = await watcher(browser, value);
  try {
    await expect(viewer.locator("#watch-status")).toContainText("Watching live");
    const again = await browser.newContext();
    try {
      const second = await again.newPage();
      await second.goto(value);
      await expect(second.locator("#watch-status")).toContainText("already used");
    } finally { await again.close(); }
  } finally { await viewerContext.close(); }
});

test("removing one viewer ends only that viewer, with the owner's reason, and keeps focus in the panel", async ({page, browser, appURL}) => {
  await openWorkspace(page, appURL);
  const id = await startShare(page, appURL);
  const first = await watcher(browser, await makeLink(page, appURL, id));
  const second = await watcher(browser, await makeLink(page, appURL, id));
  try {
    await expect(page.locator("#share-viewers li")).toHaveCount(2, {timeout: 6000});
    await expect(page.locator("#share-summary")).toContainText("2 watching");
    const removeButtons = page.getByRole("button", {name: /^Remove viewer [0-9a-f]{6}$/});
    await expect(removeButtons).toHaveCount(2);
    // Cancel returns focus to the same button.
    const firstRemove = removeButtons.first();
    await firstRemove.focus();
    await page.keyboard.press("Enter");
    await expect(page.locator("#share-confirm-dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.locator("#share-confirm-dialog")).toBeHidden();
    await expect(firstRemove).toBeFocused();
    await expect(first.viewer.locator("#watch-status")).toContainText("Watching live"); // nothing happened
    // Confirm removes the first viewer.
    await firstRemove.click();
    const began = Date.now();
    await page.getByRole("button", {name: "Remove this viewer"}).click();
    await expect(first.viewer.locator("#watch-status")).toHaveText("The owner removed you from this share.", {timeout: 1500});
    expect(Date.now() - began).toBeLessThan(2500);
    await expect(second.viewer.locator("#watch-status")).toContainText("Watching live");
    await send(page, appURL, id, "still here\r\n");
    await expect(second.viewer.locator("#watch-screen")).toContainText("still here");
    await expect(page.locator("#share-viewers li")).toHaveCount(1, {timeout: 6000});
    await expect(page.locator("#share-summary")).toContainText("1 watching");
    await expect(status(page)).toContainText(/Viewer [0-9a-f]{6} removed/);
    // The removed page does not reconnect: its session is revoked.
    const streams = [];
    first.viewer.on("request", (r) => { if (r.url().includes("/api/shares/") && r.url().includes("/watch")) streams.push(r.url()); });
    await first.viewer.waitForTimeout(2500);
    expect(streams).toEqual([]);
    // Focus is still inside the panel, on a control, not lost to the page.
    expect(await page.evaluate(() => !!document.activeElement.closest("#share-panel"))).toBe(true);
  } finally { await first.context.close(); await second.context.close(); }
});

test("Stop sharing asks first, then ends the share and the viewer reads the reason", async ({page, browser, appURL}) => {
  await openWorkspace(page, appURL);
  const id = await startShare(page, appURL);
  const {context, viewer} = await watcher(browser, await makeLink(page, appURL, id));
  try {
    await expect(page.locator("#share-summary")).toContainText("1 watching", {timeout: 6000});
    const stop = page.getByRole("button", {name: "Stop sharing"});
    await stop.click();
    await expect(page.locator("#share-confirm-dialog")).toBeVisible();
    await page.getByRole("button", {name: "Keep sharing"}).click();
    await expect(stop).toBeFocused();
    await expect(viewer.locator("#watch-status")).toContainText("Watching live");
    await stop.click();
    await page.getByRole("button", {name: "Stop this share"}).click();
    await expect(viewer.locator("#watch-status")).toHaveText("The owner stopped sharing. This share has ended.", {timeout: 2000});
    await expect(panel(page)).toBeHidden({timeout: 6000});
    await expect(idle(page)).toHaveText(IDLE);
    expect((await page.request.get(api(appURL, `/api/shares/${id}`))).status()).toBe(200);
    expect((await (await page.request.get(api(appURL, `/api/shares/${id}`))).json()).ended).toBe(true);
    // Keyboard focus is somewhere the user can continue from.
    expect(await page.evaluate(() => document.activeElement === document.body)).toBe(false);
  } finally { await context.close(); }
});

test("the status region is polite and the panel is built without HTML strings", async ({page, appURL}) => {
  await openWorkspace(page, appURL);
  await expect(status(page)).toHaveAttribute("role", "status");
  await expect(status(page)).toHaveAttribute("aria-live", "polite");
  const source = await (await page.request.get(api(appURL, "/static/share-panel.js"))).text();
  expect(source.length).toBeGreaterThan(500);
  expect(source).not.toMatch(/innerHTML|outerHTML|insertAdjacentHTML|document\.write|eval\(|new Function/);
  expect(source).toContain("createElement");
  expect(source).toContain("textContent");
});

test("the panel passes an automated accessibility check idle, active, and with a dialog open", async ({page, browser, appURL}) => {
  const audit = async (label) => {
    const result = await new AxeBuilder({page}).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
    expect(result.violations.map((v) => ({label, id: v.id, impact: v.impact, nodes: v.nodes.map((n) => n.target)}))).toEqual([]);
  };
  await openWorkspace(page, appURL);
  await audit("idle");
  const id = await startShare(page, appURL);
  const {context} = await watcher(browser, await makeLink(page, appURL, id));
  try {
    await expect(page.locator("#share-viewers li")).toHaveCount(1, {timeout: 6000});
    await audit("active");
    await page.getByRole("button", {name: "Create viewer link"}).click();
    await expect(page.locator("#share-link-dialog")).toBeVisible();
    await audit("link dialog");
    await page.keyboard.press("Escape");
    await page.getByRole("button", {name: /^Remove viewer/}).first().click();
    await expect(page.locator("#share-confirm-dialog")).toBeVisible();
    await audit("confirm dialog");
  } finally { await context.close(); }
});

for (const width of [390, 1280]) {
  test(`controls are at least 44 px and nothing overflows at ${width} px`, async ({page, browser, appURL}) => {
    await page.setViewportSize({width, height: 900});
    await openWorkspace(page, appURL);
    const id = await startShare(page, appURL);
    const {context} = await watcher(browser, await makeLink(page, appURL, id));
    try {
      await expect(page.locator("#share-viewers li")).toHaveCount(1, {timeout: 6000});
      const small = () => page.evaluate(() => [...document.querySelectorAll("#share-panel button, #share-link-dialog button, #share-confirm-dialog button")]
        .filter((b) => b.getClientRects().length > 0)
        .map((b) => { const r = b.getBoundingClientRect(); return {name: b.textContent.trim() || b.getAttribute("aria-label"), w: Math.round(r.width), h: Math.round(r.height)}; })
        .filter((r) => r.w < 44 || r.h < 44));
      const visibleButtons = () => page.evaluate(() => [...document.querySelectorAll("#share-panel button, #share-link-dialog button, #share-confirm-dialog button")].filter((b) => b.getClientRects().length > 0).length);
      expect(await visibleButtons()).toBeGreaterThanOrEqual(3);
      expect(await small(), `panel buttons at ${width}`).toEqual([]);
      await page.getByRole("button", {name: "Create viewer link"}).click();
      await expect(page.locator("#share-link-dialog")).toBeVisible();
      expect(await small(), `link dialog buttons at ${width}`).toEqual([]);
      const input = await page.locator("#share-link").boundingBox();
      expect(input.height).toBeGreaterThanOrEqual(44);
      await page.keyboard.press("Escape");
      await page.getByRole("button", {name: /^Remove viewer/}).first().click();
      expect(await small(), `confirm dialog buttons at ${width}`).toEqual([]);
      await page.keyboard.press("Escape");
      const overflow = await page.evaluate(() => ({doc: document.documentElement.scrollWidth - document.documentElement.clientWidth, panel: document.querySelector("#share-panel").scrollWidth - document.querySelector("#share-panel").clientWidth}));
      expect(overflow.doc, `document overflow at ${width}`).toBeLessThanOrEqual(0);
      expect(overflow.panel, `panel overflow at ${width}`).toBeLessThanOrEqual(0);
    } finally { await context.close(); }
  });
}
