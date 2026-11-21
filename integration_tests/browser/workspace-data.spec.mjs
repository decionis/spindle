import AxeBuilder from "@axe-core/playwright";
import {test, expect, createDecision, state} from "./fixtures.mjs";

test.beforeEach(async ({page, appURL}) => {
  await page.goto(appURL);
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
  await expect(page.locator("#nntp-status")).toHaveText("Archive connected");
});

test("remove a decision from the workspace, say what remains, and restore it", async ({page, appURL}) => {
  const keep = await createDecision(page, "Decision to keep");
  const target = await createDecision(page, "Decision to remove");
  await expect(page.locator(".decision-tab")).toHaveCount(2);

  // The dialog explains what stays elsewhere and starts on the safe choice.
  await page.locator("#forget-button").click();
  const dialog = page.locator("#forget-dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText("stays on the NNTP server");
  await expect(page.locator("#cancel-forget")).toBeFocused();
  const results = await new AxeBuilder({page}).include("#forget-dialog").analyze();
  expect(results.violations).toEqual([]);
  await page.keyboard.press("Escape");
  await expect(dialog).not.toBeVisible();
  await expect(page.locator("#forget-button")).toBeFocused();

  await page.locator("#forget-button").click();
  await page.locator("#confirm-forget").click();
  await expect(page.locator("#toast")).toContainText("NNTP server still has");
  await expect(page.locator(".decision-tab")).toHaveCount(1);
  await expect(page.locator(".decision-tab")).toHaveText("Decision to keep");
  await expect(page.locator("#decision-search")).toBeFocused();
  const after = await state(page, appURL);
  expect(after.threads.map((t) => t.root.id)).toEqual([keep.id]);
  expect((await page.request.get(new URL(`/api/export?id=${encodeURIComponent(target.id)}`, appURL).href)).status()).toBe(404);

  // Workspace data lists it for undo and shows the retention setting.
  await page.locator("#workspace-data summary").click();
  await expect(page.locator("#retention-status")).toContainText("kept forever");
  await expect(page.locator("#hidden-decisions")).toContainText("Decision to remove");
  await page.locator("#retention-days").selectOption("30");
  await expect(page.locator("#retention-status")).toContainText("older than 30 days");
  await page.locator('#hidden-decisions [data-restore]').click();
  await expect(page.locator("#toast")).toContainText("restored");
  await expect(page.locator(".decision-tab")).toHaveCount(2);
  await expect(page.locator("#hidden-decisions")).toContainText("None.");
});
