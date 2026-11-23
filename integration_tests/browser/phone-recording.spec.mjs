import AxeBuilder from "@axe-core/playwright";
import {test as base, expect} from "@playwright/test";
import {spawn} from "node:child_process";
import {fileURLToPath} from "node:url";

// Task 5.10: a paired phone plays a recording attached to the thread it was
// handed. Fictional recording text only.
const test = base.extend({
  hosted: async ({}, use) => {
    const root = fileURLToPath(new URL("../../", import.meta.url));
    const child = spawn(`${root}/bin/hosted-browser-fixture`, [], {cwd: root, stdio: ["ignore", "pipe", "pipe"]});
    const closed = new Promise((resolve) => child.once("close", resolve));
    try {
      const config = await new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error("Hosted fixture did not start")), 15000);
        let output = "";
        child.stdout.on("data", (chunk) => { output += chunk; if (output.includes("\n")) { clearTimeout(timer); resolve(JSON.parse(output.trim())); } });
        child.once("error", (error) => { clearTimeout(timer); reject(error); });
        child.once("exit", (code) => { clearTimeout(timer); reject(new Error(`Fixture exited (${code})`)); });
      });
      await use(config);
    } finally { child.kill("SIGTERM"); const force = setTimeout(() => child.kill("SIGKILL"), 4000); await closed; clearTimeout(force); }
  },
});
test.use({ignoreHTTPSErrors: true});

const cast = (events) => [JSON.stringify({version: 2, width: 80, height: 24, timestamp: 1}), ...events.map((e) => JSON.stringify(e))].join("\n") + "\n";
const RUN = cast([
  [0.1, "o", "\x1b[1;31mred bold\x1b[0m start\r\n"],
  [0.2, "o", "<script>window.__x=1</script>\r\n"],
  [0.3, "o", "<img src=x onerror=\"window.__x=1\">\r\n"],
  [8.0, "o", "later line\r\n"],
  [12.0, "o", "done\r\n"],
]);
const AXE_TAGS = ["wcag2a", "wcag2aa", "wcag21aa"];

test("a paired phone plays, pauses, seeks and shows text only for the recording in its thread", async ({page, browser, hosted}) => {
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.goto(hosted.url);
  await page.locator("#access-token").fill(hosted.token);
  await page.getByRole("button", {name: "Sign in", exact: true}).click();
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
  const session = await (await page.request.get(new URL("/api/session", hosted.url).href)).json();
  const uploaded = await page.request.post(new URL("/api/recordings?caption=Phone%20run", hosted.url).href, {
    headers: {"X-Spindle-Client": "1", "X-Spindle-CSRF": session.csrf, "Content-Type": "application/x-asciicast"},
    data: Buffer.from(RUN),
  });
  expect(uploaded.status(), await uploaded.text()).toBe(201);

  await page.locator("[data-message-id]").first().check();
  await page.locator("#resurrect-button").click();
  await page.locator("#decision-title").fill("Decision with a recording");
  await page.locator("#decision-summary").fill("The terminal shows the failing run.");
  await page.locator('[data-add-recording="decision"]').click();
  await page.locator("#recording-list button", {hasText: "Phone run"}).click();
  await page.locator("#recording-dialog").getByRole("button", {name: "Attach", exact: true}).click();
  await page.locator('#resurrect-form button[type="submit"]').click();
  await expect(page.locator("#decision-content h3")).toHaveText("Decision with a recording");
  await page.locator("#handoff-button").click();
  await expect(page.locator("#device-link-panel")).toBeVisible();
  await expect(page.locator("#device-link")).toHaveValue(/pair=/);
  const link = await page.locator("#device-link").inputValue();

  const context = await browser.newContext({ignoreHTTPSErrors: true, viewport: {width: 390, height: 844}});
  try {
    const phone = await context.newPage();
    phone.on("pageerror", (error) => errors.push(error.message));
    await phone.goto(link);
    await expect(phone.locator("#phone-context h2")).toHaveText("Decision with a recording");
    const card = phone.locator("#phone-context .recording-card");
    await expect(card).toContainText("Phone run");
    const status = card.locator(".rec-status");
    const screen = card.locator(".rec-screen");
    const press = (name) => card.getByRole("button", {name}).click();

    await expect(status).toHaveText("Paused at 0:00 of 0:12");
    await press("Play");
    await expect(screen).toContainText("start");
    await expect(status).toHaveText(/^Playing at 0:0\d of 0:12$/);
    await expect(card.getByRole("button", {name: "Pause", exact: true})).toBeVisible();
    await press("Pause");
    await expect(status).toHaveText(/^Paused at 0:0\d of 0:12$/);
    await press("Forward 5 s");
    await expect(status).toHaveText(/^Paused at 0:0[5-9] of 0:12$/);
    await press("Forward 5 s");
    await expect(status).toHaveText(/^Paused at 0:1\d of 0:12$/);
    await expect(screen).toContainText("later line");
    await press("Forward 5 s");
    await expect(status).toHaveText("Paused at 0:12 of 0:12");
    await expect(screen).toContainText("done");
    await press("Back 5 s");
    await expect(status).toHaveText(/^Paused at 0:0[5-9] of 0:12$/);
    await press("Speed 1x");
    await expect(status).toContainText("speed 2x");

    // Captured markup is shown as text.
    await expect(screen).toContainText("<script>window.__x=1</script>");
    await expect(screen).toContainText("<img src=x");
    expect(await screen.locator("script, img, a, iframe, svg").count()).toBe(0);
    expect(await phone.evaluate(() => window.__x)).toBeUndefined();

    // Text only drops colour classes.
    await press("Back 5 s");
    await expect(screen.locator(".rec-bold, [class*=rec-fg]")).toHaveCount(1);
    await press("Text only");
    await expect(status).toContainText("Text only on");
    await expect(screen.locator("*")).toHaveCount(0);
    await expect(screen).toContainText("red bold start");

    // Touch targets, overflow and axe.
    for (const b of await card.getByRole("button").all()) {
      const box = await b.boundingBox();
      expect(box.width, await b.textContent()).toBeGreaterThanOrEqual(44);
      expect(box.height, await b.textContent()).toBeGreaterThanOrEqual(44);
    }
    expect(await phone.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    const audit = await new AxeBuilder({page: phone}).withTags(AXE_TAGS).analyze();
    expect(audit.violations.map((v) => ({id: v.id, nodes: v.nodes.map((n) => n.target)}))).toEqual([]);

    // The phone cannot reach the owner's route, and a revoked handoff stops frames.
    const denied = await phone.request.get(new URL("/api/recordings/frames?from=0&to=500&asset=x", link).href);
    expect(denied.status()).toBe(403);
    await page.locator("#end-device-link").click();
    await expect(phone.locator("#phone-context")).toContainText("ended or expired");
    await expect(phone.locator(".rec-screen")).toHaveCount(0);
  } finally { await context.close(); }
  expect(errors).toEqual([]);
});
