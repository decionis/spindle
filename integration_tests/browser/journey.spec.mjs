import {readFile} from "node:fs/promises";
import {test, expect, createDecision, state} from "./fixtures.mjs";

test.beforeEach(async ({page, appURL}) => {
  await page.goto(appURL);
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
  await expect(page.locator("#nntp-status")).toHaveText("Archive connected");
});

test("first-use guide completes chat, decision, reply, export and phone journey", async ({page, appURL}) => {
  await expect(page.getByRole("heading", {name: "Save your first decision."})).toBeVisible();
  await page.locator("#message-text").fill("Let's keep the retry key stable.");
  await page.locator("#message-text").press("Enter");
  await expect(page.locator("#live-messages")).toContainText("Let's keep the retry key stable.");
  await page.getByRole("button", {name: "Choose sample messages", exact: true}).click();
  await expect(page.locator("#selection-count")).toHaveText("3 of 12 messages selected");
  await page.locator("#resurrect-button").click();
  await page.getByText("Review selected messages", {exact: true}).click();
  await expect(page.locator(".source-preview-message")).toHaveCount(3);
  await page.locator("#decision-title").fill("Keep deploy retries idempotent");
  await page.locator("#decision-summary").fill("Reuse the key after every timeout.\nA missing receipt is not a failed deployment.");
  await page.locator('#resurrect-form button[type="submit"]').click();
  await expect(page.locator("#decision-content h3")).toHaveText("Keep deploy retries idempotent");
  await expect(page.locator("#decision-content h3")).toBeFocused();
  await page.getByText("Original conversation · 3 messages", {exact: true}).click();
  await expect(page.locator("#decision-content .source-details").first()).toHaveAttribute("open", "");
  await page.locator("#reply-text").fill("Remember to test a delayed receipt.");
  await page.locator('#reply-form button[type="submit"]').click();
  await expect(page.locator("#decision-content .reply-item")).toContainText("Remember to test a delayed receipt.");
  await page.locator("#handoff-button").click();
  const phone = page.frameLocator("#phone-frame");
  await expect(phone.locator("#phone-context h2")).toHaveText("Keep deploy retries idempotent");
  await phone.locator("#phone-text").fill("Also handle partial writes from the phone.");
  await phone.locator('#phone-form button[type="submit"]').click();
  await expect(phone.locator("#phone-context")).toContainText("Also handle partial writes from the phone.");
  await phone.locator("#revoke-handoff").click();
  await expect(phone.locator("#phone-context")).toContainText("ended or expired");
  await expect(phone.locator("#phone-form")).not.toBeVisible();
  await page.locator("#close-phone").click();
  await expect(page.locator("#handoff-button")).toBeFocused();
  const downloadEvent = page.waitForEvent("download");
  await page.getByRole("link", {name: /Export .md/}).click();
  const download = await downloadEvent;
  const markdown = await readFile(await download.path(), "utf8");
  const snapshot = await state(page, appURL);
  expect(snapshot.threads).toHaveLength(1);
  expect(snapshot.threads[0].replies).toHaveLength(2);
  expect(snapshot.pending_deliveries).toBe(0);
  expect(markdown).toContain(snapshot.threads[0].root.id);
  expect(markdown).toContain("Also handle partial writes from the phone.");
  expect(markdown).toContain("Context from #build-room");
});

test("drafts survive closing the editor and reloading", async ({page}) => {
  await page.locator("#message-text").fill("An unsent chat draft 🌱");
  await page.locator("[data-message-id]").first().check();
  await page.locator("#resurrect-button").click();
  await page.locator("#decision-title").fill("Unfinished decision");
  await page.locator("#decision-summary").fill("Keep this rationale while I check another source.");
  await page.keyboard.press("Escape");
  await expect(page.locator("#resurrect-button")).toBeFocused();
  await page.reload();
  await expect(page.locator("#resurrect-button")).toHaveText("Resume decision");
  await expect(page.locator("#message-text")).toHaveValue("An unsent chat draft 🌱");
  await page.locator("#resurrect-button").click();
  await expect(page.locator("#decision-title")).toHaveValue("Unfinished decision");
  await expect(page.locator("#decision-summary")).toHaveValue("Keep this rationale while I check another source.");
  await page.locator("#discard-decision").click();
  await expect(page.locator("#resurrect-dialog")).not.toBeVisible();
  await page.locator("#hide-guide").click();
  await page.reload();
  await expect(page.locator("#irc-status")).toContainText("connected");
  await expect(page.locator("#onboarding")).not.toBeVisible();
  await page.locator("#show-guide").click();
  await expect(page.locator("#onboarding")).toBeVisible();
});

test("lost response retries the same operation after reload without duplication", async ({page, appURL}) => {
  let originalOperation;
  await page.route("**/api/resurrect", async (route) => {
    originalOperation = route.request().postDataJSON().operation_id;
    await route.fetch();
    await route.abort("failed");
  }, {times: 1});
  await page.locator("[data-message-id]").first().check();
  await page.locator("#resurrect-button").click();
  await page.locator("#decision-title").fill("Receipt may disappear");
  await page.locator("#decision-summary").fill("Retry the same operation to check the saved result.");
  await page.locator('#resurrect-form button[type="submit"]').click();
  await expect(page.locator("#decision-error")).toContainText("response could not be confirmed");
  await expect(page.locator("#decision-title")).toHaveAttribute("readonly", "");
  await page.reload();
  await page.locator("#resurrect-button").click();
  const retried = page.waitForRequest("**/api/resurrect");
  await page.locator('#resurrect-form button[type="submit"]').click();
  expect((await retried).postDataJSON().operation_id).toBe(originalOperation);
  await expect(page.locator("#resurrect-dialog")).not.toBeVisible();
  expect((await state(page, appURL)).threads).toHaveLength(1);
});

test("reply drafts and in-flight replies stay attached while changing decisions", async ({page, appURL}) => {
  const first = await createDecision(page, "Decision Alpha");
  const second = await createDecision(page, "Decision Beta");
  const alpha = page.getByRole("button", {name: "Decision Alpha", exact: true});
  const beta = page.getByRole("button", {name: "Decision Beta", exact: true});
  await alpha.click();
  await page.locator("#reply-text").fill("Reply draft for Alpha");
  await beta.click();
  await expect(page.locator("#reply-text")).toHaveValue("");
  await page.locator("#reply-text").fill("Keep Beta draft");
  await alpha.click();
  await expect(page.locator("#reply-text")).toHaveValue("Reply draft for Alpha");
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  await page.route("**/api/replies", async (route) => { await gate; await route.continue(); }, {times: 1});
  const outgoing = page.waitForRequest("**/api/replies");
  await page.locator('#reply-form button[type="submit"]').click();
  expect((await outgoing).postDataJSON().thread_id).toBe(first.id);
  await beta.click();
  await expect(page.locator("#reply-text")).toHaveValue("Keep Beta draft");
  await expect(page.locator('#reply-form button[type="submit"]')).toBeDisabled();
  release();
  await expect(page.locator('#reply-form button[type="submit"]')).toBeEnabled();
  await expect(page.locator("#reply-text")).toHaveValue("Keep Beta draft");
  const snapshot = await state(page, appURL);
  expect(snapshot.threads.find((thread) => thread.root.id === first.id).replies[0].body).toBe("Reply draft for Alpha");
  expect(snapshot.threads.find((thread) => thread.root.id === second.id).replies).toHaveLength(0);
  await page.reload();
  await expect(page.locator("#reply-text")).toHaveValue("Keep Beta draft");
});

test("search includes replies and keeps displayed, selected and submitted threads aligned", async ({page, appURL}) => {
  const target = await createDecision(page, "Older target");
  await page.locator("#reply-text").fill("needle-in-the-reply");
  await page.locator('#reply-form button[type="submit"]').click();
  await expect(page.locator(".reply-item")).toContainText("needle-in-the-reply");
  await createDecision(page, "Newer unrelated decision");
  await page.locator("#main").click({position: {x: 4, y: 4}});
  await page.keyboard.press("/");
  await expect(page.locator("#decision-search")).toBeFocused();
  await page.locator("#decision-search").fill("needle-in-the-reply");
  await expect(page.locator(".decision-tab.active")).toHaveText("Older target");
  await expect(page.locator("#decision-content h3")).toHaveText("Older target");
  await page.locator("#reply-text").fill("A correctly targeted follow-up");
  await page.locator('#reply-form button[type="submit"]').click();
  await expect(page.locator("#decision-content")).toContainText("A correctly targeted follow-up");
  expect((await state(page, appURL)).threads.find((thread) => thread.root.id === target.id).replies).toHaveLength(2);
  await page.locator("#decision-search").fill("nothing-matches-this");
  await expect(page.locator("#decision-content")).toContainText("No decisions match");
  await expect(page.locator("#reply-form")).not.toBeVisible();
  await page.locator("#clear-search").click();
  await expect(page.locator(".decision-tab")).toHaveCount(2);
});

test("chat reconnect retains text and sends once when the gateway returns", async ({page, context, appURL}) => {
  await page.locator("#message-text").fill("Keep my unsent message across disconnects");
  await context.setOffline(true);
  await expect(page.locator("#notice")).toContainText("Reconnecting");
  await expect(page.locator('#message-form button[type="submit"]')).toBeDisabled();
  await expect(page.locator("#message-text")).toHaveValue("Keep my unsent message across disconnects");
  await context.setOffline(false);
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
  await page.locator("#message-text").press("Enter");
  await expect(page.locator("#message-text")).toHaveValue("");
  expect((await state(page, appURL)).messages.filter((message) => message.text === "Keep my unsent message across disconnects")).toHaveLength(1);
});

test("input validation retains Unicode text and reports a useful error", async ({page, appURL}) => {
  const text = "🌱".repeat(100);
  await page.locator("#message-text").fill(text);
  await page.locator("#message-text").press("Enter");
  await expect(page.locator("#message-error")).toContainText("at most 360 bytes");
  await expect(page.locator("#message-text")).toHaveValue(text);
  expect((await state(page, appURL)).messages.some((message) => message.text === text)).toBe(false);
});

test("workspace and dialogs fit supported widths with usable touch targets", async ({page}, testInfo) => {
  for (const width of [390, 768, 1280, 1440]) {
    await page.setViewportSize({width, height: 900});
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
    if (width <= 768) await page.locator('[data-mobile-view-button="live"]').click();
    for (const selector of ["#guide-next", "#resurrect-button", "#message-text", "#message-form button", "#decision-search"]) {
      if (width <= 768 && selector === "#decision-search") await page.locator('[data-mobile-view-button="list"]').click();
      const box = await page.locator(selector).boundingBox();
      expect(box.width, selector).toBeGreaterThanOrEqual(44);
      expect(box.height, selector).toBeGreaterThanOrEqual(44);
    }
    await page.screenshot({path: testInfo.outputPath(`workspace-${width}.png`), fullPage: true});
    if (width <= 768) await page.locator('[data-mobile-view-button="live"]').click();
  }
  await page.setViewportSize({width: 390, height: 844});
  await page.locator("[data-message-id]").first().check();
  await page.locator("#resurrect-button").click();
  const box = await page.locator("#resurrect-dialog").boundingBox();
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(390);
  await expect(page.locator("#decision-title")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.locator("#resurrect-button")).toBeFocused();
});

test("loading state accepts search without losing or submitting a draft", async ({page}) => {
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  await page.route("**/api/state", async (route) => { await gate; await route.continue(); });
  await page.reload({waitUntil: "domcontentloaded"});
  await expect(page.locator("#message-text")).toHaveAttribute("readonly", "");
  await expect(page.locator('#message-form button[type="submit"]')).toBeDisabled();
  await expect(page.locator("#show-guide")).toBeDisabled();
  await page.locator("#decision-search").fill("search while connecting");
  release();
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
  await expect(page.locator("#decision-search")).toHaveValue("search while connecting");
  await expect(page.locator("#message-text")).not.toHaveAttribute("readonly", "");
  await expect(page.locator("#decision-content")).toContainText("No decisions match");
});


test("large loaded archives render in batches and search includes older replies", async ({page}) => {
  await page.route("**/api/state", async route => {
    const response = await route.fetch(); const data = await response.json();
    data.threads = Array.from({length:125}, (_,i)=>({root:{id:`<browser-${i}@test>`,subject:`Decision ${i}`,author:"test",body:"A saved decision",time:"2026-11-12T10:00:00Z",source_ids:[]},replies:i===124?[{id:"<older-reply@test>",author:"test",origin:"nntp",time:"2026-11-12T10:01:00Z",body:"needle in an older reply"}]:[]}));
    await route.fulfill({response,json:data});
  });
  await page.reload();
  await expect(page.locator("#decision-tabs button")).toHaveCount(50);
  await page.locator("#load-more-decisions").click();
  await expect(page.locator("#decision-tabs button")).toHaveCount(100);
  await page.locator("#decision-search").fill("needle in an older reply");
  await expect(page.locator("#decision-tabs button")).toHaveCount(1);
  await expect(page.locator("#decision-content h3")).toHaveText("Decision 124");
});

test("missing originals retain replies and restore unambiguous legacy source markers after reconciliation", async ({page}) => {
  let arrived = false, collision = false, structured = false;
  await page.route("**/api/state", async route => {
    const response = await route.fetch(); const data = await response.json();
    data.messages = [{id:"legacy-shared",network_id:"east",event_id:`irc-event:${"a".repeat(64)}`,author:"test",text:"Legacy source",time:"2026-11-12T10:00:00Z"}];
    if (collision) data.messages.push({...data.messages[0],network_id:"west",event_id:`irc-event:${"b".repeat(64)}`});
    data.threads = [{missing_root:!arrived,root:{id:"<missing-browser@test>",subject:arrived?"Original loaded":"Original decision unavailable",author:"test",body:"The original article has not been received.",time:"2026-11-12T10:00:00Z",source_ids:["legacy-shared"],sources:structured?[data.messages[0]]:[]},replies:[{id:"<kept-reply@test>",author:"test",origin:"nntp",time:"2026-11-12T10:01:00Z",body:"Keep this reply visible"}]}];
    await route.fulfill({response,json:data});
  });
  await page.reload();
  await expect(page.locator("#decision-content")).toContainText("Keep this reply visible");
  await expect(page.locator("#reply-form")).toBeHidden();
  await expect(page.locator("#handoff-button")).toHaveCount(0);
  await expect(page.locator("#live-messages .message-origin")).toHaveCount(0);
  arrived=true; await page.reload();
  await expect(page.locator("#decision-content h3")).toHaveText("Original loaded");
  await expect(page.locator("#reply-form")).toBeVisible();
  await expect(page.locator("#handoff-button")).toBeVisible();
  await expect(page.locator("#live-messages .message-origin")).toHaveText("remembered");
  collision=true; await page.reload();
  await expect(page.locator("#live-messages .message-row")).toHaveCount(2);
  await expect(page.locator("#live-messages .message-origin")).toHaveCount(0);
  structured=true; await page.reload();
  await expect(page.locator("#live-messages .message-origin")).toHaveCount(1);
  await expect(page.locator("#live-messages .message-row").first()).toContainText("remembered");
  await expect(page.locator("#live-messages .message-row").last()).not.toContainText("remembered");
});
