import AxeBuilder from "@axe-core/playwright";
import {test, expect, createDecision} from "./fixtures.mjs";

const audit = async page => {
  const result = await new AxeBuilder({page}).withTags(["wcag2a","wcag2aa","wcag21a","wcag21aa"]).analyze();
  expect(result.violations.map(v=>({id:v.id,impact:v.impact,nodes:v.nodes.map(n=>n.target)}))).toEqual([]);
};

test("workspace, decision composer and phone view pass automated accessibility checks", async ({page,appURL}) => {
  await page.goto(appURL);
  await expect(page.locator("#irc-status")).toContainText("connected");
  await audit(page);
  await page.getByRole("button",{name:"Choose sample messages",exact:true}).click();
  await page.locator("#resurrect-button").click();
  await audit(page);
  await page.locator("#cancel-resurrect").click();
  await page.locator("#resurrect-button").click();
  await page.locator("#discard-decision").click();
  await createDecision(page,"Accessible decision");
  await page.setViewportSize({width:390,height:844});
  await audit(page);
  await page.locator("#handoff-button").click();
  await expect(page.frameLocator("#phone-frame").locator("#phone-context h2")).toHaveText("Accessible decision");
  await audit(page);
});

test("Telegram confirmation and uncertain-delivery retry stay explicit and accessible",async ({page,appURL})=>{
  let account=null,pending={id:"account-test",user_id:42,chat_id:42,username:"test_owner",name:"Test"},deliveries=[];
  await page.route("**/api/telegram/status",route=>route.fulfill({json:{enabled:true,bot:"SpindleTestBot",account,pending,deliveries,notice:"",pending_updates:0}}));
  await page.route("**/api/telegram/confirm",route=>{expect(route.request().postDataJSON().id).toBe(pending.id);account=pending;pending=null;return route.fulfill({json:{paired:true}});});
  await page.route("**/api/telegram/send",route=>{
    const input=route.request().postDataJSON();expect(account).not.toBeNull();
    deliveries=[{id:input.request_id,root_id:input.thread_id,ticket_id:"fixture-ticket",text:"Spindle · Explicit test",state:"uncertain",account}];
    return route.fulfill({json:deliveries[0]});
  });
  await page.route("**/api/telegram/retry",route=>{
    const input=route.request().postDataJSON();
    if (!input.allow_duplicate) return route.fulfill({status:400,json:{error:"Explicitly accept a possible duplicate before retrying."}});
    deliveries[0].state="delivered";return route.fulfill({json:deliveries[0]});
  });
  await page.goto(appURL);await expect(page.locator("#irc-status")).toContainText("connected");
  const article = await createDecision(page,"Explicit Telegram destination");
  await page.locator("#telegram-handoff").click();
  await expect(page.locator("#telegram-destination")).toContainText("test_owner");
  await expect(page.locator("#telegram-send")).toBeHidden();
  await page.locator("#telegram-confirm").click();
  await expect(page.locator("#telegram-preview")).toContainText("Explicit Telegram destination");
  await page.locator("#telegram-send").click();
  await expect(page.locator("#telegram-deliveries")).toContainText("Delivery uncertain");
  await page.setViewportSize({width:390,height:844});
  await audit(page);
  await page.getByRole("button",{name:"Retry delivery",exact:true}).click();
  await expect(page.locator("#telegram-error")).toContainText("possible duplicate");
  await page.getByRole("checkbox",{name:"I accept that retrying could send a duplicate."}).check();
  await page.getByRole("button",{name:"Retry delivery",exact:true}).click();
  await expect(page.locator("#telegram-deliveries strong")).toHaveText("delivered");
  // A background reply replaces the original handoff button while the modal
  // is open. Closing must focus its current replacement, not a detached node.
  const reply = await page.request.post(new URL("/api/replies",appURL).href,{headers:{"X-Spindle-Client":"1"},data:{thread_id:article.id,text:"Updated while Telegram is open.",request_id:"telegram-modal-focus"}});
  expect(reply.ok(),await reply.text()).toBeTruthy();
  await expect(page.locator("#decision-content")).toContainText("Updated while Telegram is open.");
  await page.locator("#close-telegram").click();
  await expect(page.locator("#telegram-handoff")).toBeFocused();
});

test("no static script builds markup from strings", async ({page,appURL}) => {
  // Task 3.10: new and old browser code alike builds DOM with createElement and textContent.
  const forbidden = /innerHTML|outerHTML|insertAdjacentHTML/;
  const sources = new Set();
  await page.goto(appURL);
  await createDecision(page,"No markup strings");
  for (const src of await page.locator("script[src]").evaluateAll(list => list.map(s => s.getAttribute("src")))) sources.add(src);
  await page.goto(new URL("/phone?ticket=none",appURL).href);
  for (const src of await page.locator("script[src]").evaluateAll(list => list.map(s => s.getAttribute("src")))) sources.add(src);
  expect(sources.size).toBeGreaterThan(5);
  const offenders = [];
  for (const src of sources) {
    const body = await (await page.request.get(new URL(src,appURL).href)).text();
    if (forbidden.test(body)) offenders.push(src);
  }
  expect(offenders).toEqual([]);
});
