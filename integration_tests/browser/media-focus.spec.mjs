import {fileURLToPath} from "node:url";
import {test, expect} from "./fixtures.mjs";

const imagePath = fileURLToPath(new URL("./fixtures/diagram.png", import.meta.url));

// The image preview must return focus to its button even when the decision
// view is redrawn while the dialog is open or just after it closes. A chat
// message from another client makes the workspace redraw. This was the cause
// of an intermittent CI failure in revision.spec.mjs.
test("image preview returns focus after the decision view redraws", async ({page, appURL}) => {
  await page.goto(appURL);
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
  await page.locator("[data-message-id]").first().check();
  await page.locator("#resurrect-button").click();
  await page.locator("#decision-title").fill("Decision with a picture");
  await page.locator("#decision-summary").fill("Focus must come back.");
  await page.locator('[data-add-attachment="decision"]').click();
  await page.locator("#attachment-file").setInputFiles(imagePath);
  await page.locator("#attachment-alt").fill("A diagram");
  await page.locator("#attachment-upload").click();
  await expect(page.locator("#decision-attachments")).toContainText("A diagram");
  await page.locator('#resurrect-form button[type="submit"]').click();
  await expect(page.locator("#decision-content h3")).toHaveText("Decision with a picture");

  const send = (text) => page.request.post(new URL("/api/messages", appURL).href, {
    headers: {"X-Spindle-Client": "1"}, data: {text, request_id: crypto.randomUUID().replace(/-/g, "").slice(0, 16)},
  });
  const threadID = await page.locator("#decision-content").getAttribute("data-thread-id");
  const reply = (text) => page.request.post(new URL("/api/replies", appURL).href, {
    headers: {"X-Spindle-Client": "1"}, data: {thread_id: threadID, text, request_id: crypto.randomUUID().replace(/-/g, "").slice(0, 16)},
  });
  for (let round = 0; round < 3; round++) {
    const preview = page.locator("#decision-content [data-media-preview]").first();
    const before = await preview.elementHandle();
    await preview.click();
    await expect(page.locator("#media-dialog")).toBeVisible();
    // Redraw while the dialog is open, then wait until the button was replaced.
    expect((await send(`redraw ${round}`)).ok()).toBeTruthy();
    await expect.poll(() => before.evaluate((el) => el.isConnected)).toBe(false);
    await page.locator("#close-media").click();
    await expect(page.locator("#decision-content [data-media-preview]").first()).toBeFocused();
    // Redraw right after closing: a reply changes the thread, so the decision
    // view is rebuilt. Focus must move to the new, equivalent button.
    const after = await page.locator("#decision-content [data-media-preview]").first().elementHandle();
    expect((await reply(`after ${round}`)).ok()).toBeTruthy();
    await expect.poll(() => after.evaluate((el) => el.isConnected)).toBe(false);
    await expect(page.locator("#decision-content [data-media-preview]").first()).toBeFocused();
  }
});
