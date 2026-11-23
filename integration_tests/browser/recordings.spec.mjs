import AxeBuilder from "@axe-core/playwright";
import {test, expect, createDecision, state} from "./fixtures.mjs";

// asciicast v2 text from [seconds, "o"|"r", data] events.
function cast(events, width = 80, height = 24) {
  return [JSON.stringify({version: 2, width, height, timestamp: 1}), ...events.map((e) => JSON.stringify(e))].join("\n") + "\n";
}
const COLORS = "\x1b[1;31mred bold\x1b[0m \x1b[38;5;208morange\x1b[0m \x1b[38;2;10;200;30mgreen\x1b[0m plain\r\n";
const plainCast = () => cast([[0.1, "o", "$ make test\r\n"], [3.0, "o", "ok\r\n"], [12.0, "o", "done\r\n"]]);
const colorCast = () => cast([[0.1, "o", COLORS], [12.0, "o", "done\r\n"]]);

async function upload(page, appURL, caption, body) {
  const response = await page.request.post(new URL(`/api/recordings?caption=${encodeURIComponent(caption)}`, appURL).href, {
    headers: {"X-Spindle-Client": "1", "Content-Type": "application/x-asciicast"},
    data: Buffer.from(body),
  });
  expect(response.status(), await response.text()).toBe(201);
  return response.json();
}
async function openEditor(page) {
  await page.locator("[data-message-id]").first().check();
  await page.locator("#resurrect-button").click();
  await page.locator("#decision-title").fill("Decision with a recording");
  await page.locator("#decision-summary").fill("The terminal shows the failing run.");
}
async function openAttach(page, kind = "decision") {
  const opener = page.locator(`[data-add-recording="${kind}"]`);
  await opener.click();
  const dialog = page.locator("#recording-dialog");
  await expect(dialog).toBeVisible();
  return {opener, dialog};
}
async function choose(dialog, caption) {
  await dialog.locator("#recording-list button", {hasText: caption}).click();
  await expect(dialog.locator(".rec-screen")).toBeVisible();
}
const button = (scope, name) => scope.getByRole("button", {name});

test.beforeEach(async ({page, appURL}) => {
  await page.goto(appURL);
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
  await expect(page.locator("#nntp-status")).toHaveText("Archive connected");
});

test("attach a recording with no hits, keep it across a reload, save it and play it in the thread", async ({page, appURL}) => {
  await upload(page, appURL, "Failing make run", plainCast());
  await openEditor(page);
  const {dialog} = await openAttach(page);
  await expect(dialog.locator("#recording-list")).toContainText("Failing make run");
  await expect(dialog.locator("#recording-list")).toContainText("0:12");
  await expect(dialog.locator("#recording-list")).toContainText("80x24");
  await choose(dialog, "Failing make run");
  // Nothing attaches until Attach is pressed.
  await expect(dialog.locator("#recording-hits")).toBeHidden();
  await expect(button(dialog, "Attach")).toBeEnabled();
  expect((await state(page, appURL)).threads).toHaveLength(0);
  await expect(page.locator("#decision-attachments")).toHaveText("");
  await button(dialog, "Attach").click();
  await expect(dialog).not.toBeVisible();
  await expect(page.locator("#decision-attachments")).toContainText("Terminal recording · Failing make run · 0:12 · 80x24");

  await page.keyboard.press("Escape");
  await page.reload();
  await page.locator("#resurrect-button").click();
  await expect(page.locator("#decision-attachments")).toContainText("Terminal recording · Failing make run · 0:12 · 80x24");
  await page.locator('#decision-attachments [data-remove-attachment]').click();
  await expect(page.locator("#decision-attachments")).toHaveText("");
  // It is listed again once removed from the draft.
  const second = await openAttach(page);
  await choose(second.dialog, "Failing make run");
  await button(second.dialog, "Attach").click();
  await page.locator('#resurrect-form button[type="submit"]').click();
  await expect(page.locator("#decision-content h3")).toHaveText("Decision with a recording");

  const card = page.locator("#decision-content .recording-card");
  await expect(card).toContainText("Terminal recording · Failing make run · 0:12 · 80x24");
  await page.emulateMedia({reducedMotion: "reduce"});
  await button(card, /^Play/).click();
  const view = page.locator("#recording-view-dialog");
  await expect(view).toBeVisible();
  await expect(view.locator(".rec-status")).toHaveText("Paused at 0:00 of 0:12");
  await button(view, "Play").click();
  await expect(view.locator(".rec-status")).toContainText("Playing");
  await expect(view.locator(".rec-screen")).toContainText("$ make test");
  await button(view, "Pause").click();
  await expect(view.locator(".rec-status")).toContainText("Paused at 0:0");
  await page.keyboard.press("Escape");
  await expect(view).not.toBeVisible();
  await expect(button(card, /^Play/)).toBeFocused();

  // The same recording attaches to a reply.
  await upload(page, appURL, "Reply run", plainCast());
  await page.locator("#reply-text").fill("Here is another run.");
  const reply = await openAttach(page, "reply");
  await choose(reply.dialog, "Reply run");
  // Reduced motion is still on, so nothing played yet and Attach waits for Play.
  await expect(button(reply.dialog, "Attach")).toBeDisabled();
  await button(reply.dialog, "Play").click();
  await button(reply.dialog, "Attach").click();
  await expect(page.locator("#reply-attachments")).toContainText("Terminal recording · Reply run");
  await page.locator('#reply-form button[type="submit"]').click();
  await expect(page.locator("#decision-content .recording-card")).toHaveCount(2);
});

test("a recording with scan hits shows positions only and needs the checkbox", async ({page, appURL}) => {
  const secret = "AK" + "IA" + "ABCDEFGHIJKLMNOP"; // built at runtime, never written in source
  await upload(page, appURL, "Leaky run", cast([[0.1, "o", "$ env\r\n"], [0.5, "o", `KEY=${secret}\r\n`], [2, "o", "done\r\n"]]));
  await openEditor(page);
  const {dialog} = await openAttach(page);
  await expect(dialog.locator("#recording-list")).toContainText("Leaky run");
  await choose(dialog, "Leaky run");
  const hits = dialog.locator("#recording-hits");
  await expect(hits).toBeVisible();
  await expect(hits).toContainText("00:00");
  await expect(hits).toContainText("line");
  await expect(dialog).not.toContainText(secret);
  const attach = button(dialog, "Attach");
  await expect(attach).toBeDisabled();
  await page.waitForTimeout(500);
  await expect(attach).toBeDisabled();
  const reviewed = dialog.getByLabel("I reviewed these positions");
  await reviewed.check();
  await expect(attach).toBeEnabled();
  await reviewed.uncheck();
  await expect(attach).toBeDisabled();
  await reviewed.check();
  await attach.click();
  await expect(page.locator("#decision-attachments")).toContainText("Leaky run");
});

test("Escape closes the dialog and returns focus to the opening button", async ({page, appURL}) => {
  await upload(page, appURL, "Escape run", plainCast());
  await openEditor(page);
  const {opener, dialog} = await openAttach(page);
  await page.keyboard.press("Escape");
  await expect(dialog).not.toBeVisible();
  await expect(opener).toBeFocused();
  // Also from the player stage.
  await opener.click();
  await choose(dialog, "Escape run");
  await page.keyboard.press("Escape");
  await expect(dialog).not.toBeVisible();
  await expect(opener).toBeFocused();
  expect((await page.request.get(new URL("/api/recordings", appURL).href)).ok()).toBeTruthy();
});

test("a slow list response from a closed dialog never fills the reopened dialog", async ({page, appURL}) => {
  await upload(page, appURL, "Stale run", plainCast());
  await openEditor(page);
  let requests = 0;
  await page.route("**/api/recordings", async (route) => {
    if (route.request().method() !== "GET") return route.continue();
    requests++;
    if (requests === 1) await new Promise((resolve) => setTimeout(resolve, 800));
    return route.continue();
  });
  const {opener, dialog} = await openAttach(page);
  await page.keyboard.press("Escape");
  await expect(dialog).not.toBeVisible();
  await opener.click();
  await expect(dialog).toBeVisible();
  const list = dialog.locator("#recording-list");
  await expect(list.locator("button", {hasText: "Stale run"})).toHaveCount(1);
  // Let the first (stale) response arrive and be handled.
  await expect.poll(() => requests).toBe(2);
  await page.waitForTimeout(1200);
  await expect(list.locator("button", {hasText: "Stale run"})).toHaveCount(1);
  await expect(list.locator("button")).toHaveCount(1);
});

test("play, pause, seek and speed are stated in text", async ({page, appURL}) => {
  await page.emulateMedia({reducedMotion: "reduce"});
  await upload(page, appURL, "Controls run", plainCast());
  await openEditor(page);
  const {dialog} = await openAttach(page);
  await choose(dialog, "Controls run");
  const status = dialog.locator(".rec-status");
  // Reduced motion: no autoplay, and Attach waits for Play.
  await expect(status).toHaveText("Paused at 0:00 of 0:12");
  await page.waitForTimeout(700);
  await expect(status).toHaveText("Paused at 0:00 of 0:12");
  await expect(button(dialog, "Attach")).toBeDisabled();
  await button(dialog, "Play").click();
  await expect(status).toContainText("Playing");
  await expect(button(dialog, "Attach")).toBeEnabled();
  await button(dialog, "Pause").click();
  await expect(status).toContainText("Paused at 0:0");
  await button(dialog, "Forward 5 s").click();
  await expect(status).toHaveText("Paused at 0:05 of 0:12");
  await button(dialog, "Forward 5 s").click();
  await expect(status).toHaveText("Paused at 0:10 of 0:12");
  await button(dialog, "Forward 5 s").click();
  await expect(status).toHaveText("Paused at 0:12 of 0:12");
  await expect(dialog.locator(".rec-screen")).toContainText("done");
  await button(dialog, "Back 5 s").click();
  await expect(status).toHaveText("Paused at 0:07 of 0:12");
  await expect(dialog.locator(".rec-screen")).toContainText("ok");
  await button(dialog, /^Speed 1x/).click();
  await expect(button(dialog, /^Speed 2x/)).toBeVisible();
  await expect(status).toHaveText("Paused at 0:07 of 0:12, speed 2x");
  await button(dialog, "Play").click();
  await expect(status).toContainText("Playing at");
  await expect(status).toContainText("speed 2x");
  // Playing 5 s at 2x ends the recording in text.
  await expect(status).toHaveText("Finished at 0:12 of 0:12, speed 2x", {timeout: 6000});
  // The status is a polite live region and is not rewritten on every tick.
  await expect(status).toHaveAttribute("role", "status");
  await expect(status).toHaveAttribute("aria-live", "polite");
  await button(dialog, /^Speed 2x/).click();
  await button(dialog, "Back 5 s").click();
  const writes = await status.evaluate((el) => new Promise((resolve) => {
    let n = 0;
    const observer = new MutationObserver(() => { n++; });
    observer.observe(el, {childList: true, characterData: true, subtree: true});
    document.querySelector("#recording-dialog .rec-play").click();
    setTimeout(() => { observer.disconnect(); resolve(n); }, 2000);
  }));
  expect(writes, "live region writes during 2 s of playback").toBeLessThanOrEqual(2);
});

test("Text only removes colour classes and styles", async ({page, appURL}) => {
  await page.emulateMedia({reducedMotion: "reduce"});
  await upload(page, appURL, "Colour run", colorCast());
  await openEditor(page);
  const {dialog} = await openAttach(page);
  await choose(dialog, "Colour run");
  await button(dialog, "Forward 5 s").click();
  const screen = dialog.locator(".rec-screen");
  await expect(screen).toContainText("red bold orange green plain");
  const coloured = screen.locator('[class*="rec-fg-"], [style*="color"]');
  expect(await coloured.count()).toBeGreaterThanOrEqual(3);
  await expect(screen.locator(".rec-bold")).toHaveCount(1);
  const toggle = button(dialog, "Text only");
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-pressed", "true");
  await expect(screen).toContainText("red bold orange green plain");
  expect(await screen.locator('[class], [style]').count()).toBe(0);
  await expect(dialog.locator(".rec-status")).toContainText("Text only");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  expect(await screen.locator('[class*="rec-fg-"], [style*="color"]').count()).toBeGreaterThanOrEqual(3);
});

test("captured markup, OSC 52 and OSC 8 create no elements and run nothing", async ({page, appURL}) => {
  await page.emulateMedia({reducedMotion: "reduce"});
  const events = [
    [0.1, "o", "<script>window.__x=1</script>\r\n"],
    [0.2, "o", "<img src=x onerror=\"window.__x=1\">\r\n"],
    [0.3, "o", "\x1b]52;c;aGVsbG8=\x07clip\r\n"],
    [0.4, "o", "\x1b]8;;https://evil.example/\x07linktext\x1b]8;;\x07\r\n"],
    [0.5, "o", "\x1b]0;title\x07end\r\n"],
  ];
  await upload(page, appURL, "Hostile run", cast(events));
  await openEditor(page);
  const {dialog} = await openAttach(page);
  await choose(dialog, "Hostile run");
  await button(dialog, "Forward 5 s").click();
  const screen = dialog.locator(".rec-screen");
  await expect(screen).toContainText("<script>window.__x=1</script>");
  await expect(screen).toContainText("<img src=x");
  await expect(screen).toContainText("linktext");
  await expect(screen).not.toContainText("evil.example");
  await expect(screen).not.toContainText("aGVsbG8");
  expect(await screen.locator("script, img, a, iframe, svg").count()).toBe(0);
  const tags = await screen.evaluate((pre) => [...pre.querySelectorAll("*")].map((el) => el.tagName));
  expect(tags.filter((t) => t !== "SPAN")).toEqual([]);
  expect(await page.evaluate(() => window.__x)).toBeUndefined();
  expect(await page.locator("#recording-dialog a, #recording-dialog img").count()).toBe(0);
});

test("a removed and restored decision shows the recording as no longer available", async ({page, appURL}) => {
  const ref = await upload(page, appURL, "Gone run", plainCast());
  await openEditor(page);
  const {dialog} = await openAttach(page);
  await choose(dialog, "Gone run");
  await button(dialog, "Attach").click();
  await page.locator('#resurrect-form button[type="submit"]').click();
  await expect(page.locator("#decision-content .recording-card")).toContainText("Terminal recording · Gone run");
  await expect(button(page.locator("#decision-content"), /^Play/)).toBeVisible();

  await page.locator("#forget-button").click();
  await page.locator("#confirm-forget").click();
  await expect(page.locator(".decision-tab")).toHaveCount(0);
  await page.locator("#workspace-data summary").click();
  await page.locator("#hidden-decisions [data-restore]").click();
  await expect(page.locator(".decision-tab")).toHaveCount(1);

  const card = page.locator("#decision-content .recording-card");
  await expect(card).toContainText("Terminal recording no longer available");
  await expect(card).toContainText("Gone run");
  await expect(card).toContainText(ref.hash);
  await expect(card.getByRole("button")).toHaveCount(0);
  await expect(card).not.toContainText("0:12");
});

test("the attach dialog and the player pass an accessibility check", async ({page, appURL}) => {
  await page.emulateMedia({reducedMotion: "reduce"});
  await upload(page, appURL, "Axe run", colorCast());
  await openEditor(page);
  const {dialog} = await openAttach(page);
  let audit = await new AxeBuilder({page}).include("#recording-dialog").withTags(["wcag2a", "wcag2aa", "wcag21aa"]).analyze();
  expect(audit.violations.map((v) => ({id: v.id, nodes: v.nodes.map((n) => n.target)}))).toEqual([]);
  await choose(dialog, "Axe run");
  await button(dialog, "Forward 5 s").click();
  await expect(dialog.locator(".rec-screen")).toContainText("orange");
  audit = await new AxeBuilder({page}).include("#recording-dialog").withTags(["wcag2a", "wcag2aa", "wcag21aa"]).analyze();
  expect(audit.violations.map((v) => ({id: v.id, nodes: v.nodes.map((n) => n.target)}))).toEqual([]);
  // Visible focus on a control.
  await button(dialog, "Play").focus();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Shift+Tab");
  await expect(button(dialog, "Play")).toBeFocused();
  const outline = await button(dialog, "Play").evaluate((el) => { const c = getComputedStyle(el); return {style: c.outlineStyle, width: parseFloat(c.outlineWidth)}; });
  expect(outline.style).not.toBe("none");
  expect(outline.width).toBeGreaterThanOrEqual(2);
  await button(dialog, "Play").click();
  await button(dialog, "Attach").click();
  await page.locator('#resurrect-form button[type="submit"]').click();
  await button(page.locator("#decision-content"), /^Play/).click();
  await expect(page.locator("#recording-view-dialog .rec-screen")).toBeVisible();
  audit = await new AxeBuilder({page}).include("#recording-view-dialog").withTags(["wcag2a", "wcag2aa", "wcag21aa"]).analyze();
  expect(audit.violations.map((v) => ({id: v.id, nodes: v.nodes.map((n) => n.target)}))).toEqual([]);
});

for (const width of [390, 1280]) {
  test(`player controls are at least 44x44 and nothing overflows at ${width} px`, async ({page, appURL}) => {
    await page.setViewportSize({width, height: width === 390 ? 844 : 900});
    await page.emulateMedia({reducedMotion: "reduce"});
    await upload(page, appURL, "Size run", colorCast());
    await page.goto(appURL);
    await expect(page.locator("#irc-status")).toHaveText("Live room connected");
    if (width === 390) await page.evaluate(() => { document.body.dataset.mobileView = "live"; });
    await openEditor(page);
    const {dialog} = await openAttach(page);
    await choose(dialog, "Size run");
    await button(dialog, "Forward 5 s").click();
    const names = [/^Play$/, /^Back 5 s$/, /^Forward 5 s$/, /^Speed 1x/, /^Text only$/, /^Attach$/];
    for (const name of names) {
      const box = await button(dialog, name).boundingBox();
      expect(box, String(name)).not.toBeNull();
      expect(box.width, `${name} width`).toBeGreaterThanOrEqual(44);
      expect(box.height, `${name} height`).toBeGreaterThanOrEqual(44);
    }
    const overflow = await page.evaluate(() => ({
      page: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      dialog: (() => { const d = document.querySelector("#recording-dialog"); return d.scrollWidth - d.clientWidth; })(),
    }));
    expect(overflow).toEqual({page: 0, dialog: 0});
    const rect = await dialog.boundingBox();
    expect(rect.x).toBeGreaterThanOrEqual(0);
    expect(rect.x + rect.width).toBeLessThanOrEqual(width);
  });
}

test("the phone simulator shows the recording card with a player", async ({page, appURL}) => {
  await upload(page, appURL, "Phone run", plainCast());
  await openEditor(page);
  const {dialog} = await openAttach(page);
  await choose(dialog, "Phone run");
  await button(dialog, "Attach").click();
  await page.locator('#resurrect-form button[type="submit"]').click();
  await expect(page.locator("#decision-content h3")).toHaveText("Decision with a recording");
  await page.locator("#handoff-button").click();
  const phone = page.frameLocator("#phone-frame");
  const card = phone.locator("#phone-context .recording-card");
  await expect(card).toContainText("Phone run");
  await expect(card).toContainText("0:12");
  await expect(card.getByRole("button", {name: "Play", exact: true})).toBeVisible();
  await expect(phone.locator(".rec-screen")).toHaveCount(1);
});
