import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {createRequire} from "node:module";
import test from "node:test";
import {createCodeMap, searchNodes} from "./ui/model.js";

const snapshot = {
  workspace: "fixture", revision: "r1", name: "fixture",
  packages: [
    {id: "jobs", name: "jobs", lines: 12, files: [
      {id: "jobs/task.go", name: "task.go", lines: 4, symbols: [
        {id: "jobs#Task", name: "Task", kind: "struct", line: 3, end: 3},
      ]},
      {id: "jobs/run.go", name: "run.go", lines: 8, symbols: [
        {id: "jobs#Task.Run", name: "Run", kind: "method", line: 5, end: 6,
          recv: "Task", receiverId: "jobs#Task", routes: [{kind: "call", key: "store.save"}]},
      ]},
    ]},
    {id: "store", name: "store", lines: 9, files: [
      {id: "store/db.go", name: "db.go", lines: 9, symbols: [
        {id: "store#Save", name: "Save", kind: "func", line: 3, end: 4},
        {id: "store#main", name: "main", kind: "func", line: 6, end: 9, routes: [
          {kind: "register", key: "store.save", handler: "store#Save"},
          {kind: "register", key: "store.save"},
        ]},
      ]},
    ]},
  ],
};

test("method ownership and inferred routes agree at symbol, file and package levels", () => {
  const before = JSON.stringify(snapshot);
  const {nodes} = createCodeMap(snapshot);
  const run = nodes.get("jobs#Task.Run");
  assert.equal(nodes.get("jobs#Task").methods[0], run);
  assert.ok(nodes.get("jobs/task.go").outgoing.get("jobs/run.go").has("拥有方法"));
  assert.ok(run.outgoing.get("store#Save").has("路由 · store.save"));
  assert.ok(!run.outgoing.has("store#main"));
  assert.ok(nodes.get("store").incoming.has("jobs"));
  assert.equal(JSON.stringify(snapshot), before);
});

test("file-level imports connect file nodes without a self package edge", () => {
  const files = [
    {id: "core/a.h", name: "a.h", imports: [], external: [], symbols: []},
    {id: "core/b.cpp", name: "b.cpp", imports: [], fileImports: ["core/a.h"], external: [], symbols: []},
  ];
  const {nodes} = createCodeMap({packages: [{id: "core", name: "core", files}]});
  assert.ok(nodes.get("core/b.cpp").outgoing.get("core/a.h").has("导入"));
  assert.ok(nodes.get("core/a.h").incoming.get("core/b.cpp").has("导入"));
  assert.ok(!nodes.get("core").outgoing.has("core"));
});

test("search accepts pasted tool IDs, Windows paths, locations and routing keys", () => {
  const {nodes, pkgs} = createCodeMap(snapshot);
  const find = q => searchNodes(nodes, pkgs, q).map(n => n.id);
  assert.deepEqual(find("jobs#Task.Run"), ["jobs#Task.Run"]);
  assert.deepEqual(find("jobs\\run.go"), ["jobs/run.go"]);
  assert.deepEqual(find("jobs/run.go#L5-L6"), ["jobs#Task.Run"]);
  assert.deepEqual(find("task.run STORE.SAVE"), ["jobs#Task.Run"]);
  assert.deepEqual(find(""), ["jobs", "store"]);
});

// Exercise the built UI in a real browser. No running Host, user storage or
// provider is needed for this component test.
const browserTest = {skip: process.env.CODE_CONTEXT_TEST_BROWSER !== "1"};
async function browserMap(t, snapshot) {
  const {chromium} = createRequire(import.meta.url)("playwright");
  const browser = await chromium.launch({channel: "chrome", headless: true});
  t.after(() => browser.close());
  const page = await browser.newPage({viewport: {width: 1200, height: 800}});
  page.setDefaultTimeout(4000);
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  const base = new URL("../../dist/plugins/code-context/ui/", import.meta.url);
  await page.route("**/*", route => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/") return route.fulfill({contentType: "text/html", body: '<main style="width:800px;height:740px"></main><aside></aside>'});
    if (!/^\/(app|model|icons|relations|i18n|tree)\.js$/.test(path)) return route.abort();
    return route.fulfill({path: new URL(path.slice(1), base), contentType: "text/javascript"});
  });
  await page.goto("http://map.test/");
  await page.evaluate(async ({snapshot, markup, styleText}) => {
    const {initCodeMap} = await import("/app.js");
    const root = document.querySelector("main").attachShadow({mode: "open"});
    const right = document.querySelector("aside").attachShadow({mode: "open"});
    root.innerHTML = "<style>" + styleText + "</style>" + markup;
    const panel = {mount(el) { right.replaceChildren(el); }, restore() {}, unmount() {}};
    const map = initCodeMap(root, snapshot, {
      panel, styleText, sessionKey: "demo",
      source: async () => ({start: 5, end: 6, total: 8, content: "body"}),
      draft: async () => ({"jobs#Task.Run": "pending text"}),
    });
    const {useLocale} = await import("/i18n.js");
    window.switchLanguage = locale => {
      useLocale(locale);
      map.refreshLocale();
    };
  }, {snapshot, markup: await readFile(new URL("index.html", base), "utf8"),
      styleText: await readFile(new URL("style.css", base), "utf8")});
  t.after(() => assert.deepEqual(errors, []));
  return page;
}

test("shadow DOM dialogs dispatch search, scope and approval actions", browserTest, async t => {
  const page = await browserMap(t, snapshot);
  const click = selector => page.locator(selector).first().click();
  await click(".searchbar");
  await page.fill("#query", "jobs#Task.Run");
  await click("#hits .row-add");
  assert.equal(await page.getAttribute("#hits .row-add", "aria-pressed"), "true");
  await page.press("#query", "Enter");
  assert.equal(await page.isVisible("#query"), false);
  assert.equal(await page.textContent("#detail-name"), "Task.Run");
  await click("#inspector [data-act=draft]");
  await click("#generate");
  assert.equal(await page.inputValue("#note"), "pending text");
  await click("#dialog [data-act=close]");
  await click("[data-act=preview]");
  assert.doesNotMatch(await page.inputValue("#prompt"), /pending text|body/);
  await click("#dialog [data-act=close]");
  await click("#inspector [data-act=draft]");
  await page.fill("#note", "approved text");
  await click("#dialog [data-act=approve]");
  await click("[data-act=preview]");
  assert.match(await page.inputValue("#prompt"), /approved text/);
});

test("hover immediately lists up to 200 symbols and keeps the card scrollable", browserTest, async t => {
  const packages = [200, 201].map(count => {
    const id = "p" + count;
    const symbols = Array.from({length: count}, (_, i) => ({
      id: id + "#F" + i, name: "F" + i, kind: "func", line: i + 1, end: i + 1,
    }));
    return {id, name: id, lines: count, files: [{id: id + "/f.go", name: "f.go", lines: count, symbols}]};
  });
  const page = await browserMap(t, {...snapshot, packages});
  const tile = id => page.locator(`[data-node="${id}"]`);
  const tip = page.locator("#tooltip");
  const rows = tip.locator(".tip-sym");
  await tile("p200").hover();
  assert.equal(await tip.isVisible(), true);
  assert.equal(await rows.count(), 200);
  const box = await tile("p200").boundingBox(), card = await tip.boundingBox();
  const side = card.x < box.x ? -1 : 1;
  const edge = side < 0 ? box.x : box.x + box.width;
  const y = box.y + box.height / 2;
  // Cross the gap one pixel at a time, including any underlying tile.
  await page.mouse.move(edge - side * 2, y);
  await page.mouse.move(edge + side * 14, y, {steps: 16});
  await page.mouse.move(card.x + card.width / 2, card.y + card.height / 2);
  const body = await tip.locator(".tip-body").elementHandle();
  await page.mouse.wheel(0, 10000);
  await page.waitForFunction(el => el.scrollTop > 0 && el.scrollTop + el.clientHeight >= el.scrollHeight - 1, body);
  assert.equal(await rows.last().locator(".tip-sym-name").textContent(), "F199");
  await page.keyboard.press("Escape");
  assert.equal(await tip.isVisible(), false);
  await tile("p201").hover();
  assert.equal(await rows.count(), 0);
  assert.match(await tip.innerText(), /201 个符号/);
  await page.mouse.move(5, 5);
  assert.equal(await tip.isVisible(), false);
  await tile("p200").dblclick();
  await tile("p200/f.go").hover();
  assert.equal(await rows.count(), 200);
});

test("language changes keep map selection, graph view and draft instructions", browserTest, async t => {
  const page = await browserMap(t, snapshot);
  await page.evaluate(() => window.switchLanguage("en"));
  assert.equal(await page.getAttribute(".searchbar", "title"), "Search packages, files or symbols (Ctrl+K)");
  await page.fill("#request", "保留中文 · Keep this request");
  await page.locator(".tile [data-act=add]").first().click();
  await page.locator('[data-act="graph"]').click();
  assert.match(await page.innerText(".cc-rel"), /Route · store.save/);
  await page.evaluate(() => window.switchLanguage("zh-CN"));
  assert.match(await page.innerText(".cc-rel"), /路由 · store.save/);
  assert.equal(await page.textContent("#num"), "1");
  assert.equal(await page.inputValue("#request"), "保留中文 · Keep this request");
  await page.evaluate(() => window.switchLanguage("en"));
  await page.locator("[data-act=preview]").click();
  const prompt = await page.inputValue("#prompt");
  assert.match(prompt, /保留中文 · Keep this request/);
  assert.match(prompt, /## Files and symbols to edit/);
  assert.match(prompt, /ask for approval first/);
});

test("empty maps localize analysis instructions after mounting", browserTest, async t => {
  const page = await browserMap(t, {...snapshot, packages: [], warnings: ["无法打开 示例.go"]});
  await page.evaluate(() => window.switchLanguage("en"));
  assert.match(await page.innerText(".empty-workspace"), /Cannot open 示例.go/);
  await page.evaluate(() => window.switchLanguage("zh-CN"));
  assert.match(await page.innerText(".empty-workspace"), /无法打开 示例.go/);
});

test("search paginates beyond 80 and resets both scroll and filters", browserTest, async t => {
  const symbols = Array.from({length:206}, (_, i) => ({
    id: "shop#Context" + i, name: "Context" + i, kind: "func", line: i+1, end: i+1,
  }));
  const page = await browserMap(t, {...snapshot, packages:[...snapshot.packages,
    {id:"shop",name:"shop",lines:206,files:[{id:"shop/shop.go",name:"shop.go",lines:206,symbols}]}]});
  await page.click(".searchbar");
  await page.fill("#query", "Context");
  assert.equal(await page.textContent("#hit-page"), "1 / 3");
  await page.click("#next-hits");
  await page.click("#next-hits");
  assert.equal(await page.locator("#hits .jump").count(), 46);
  await page.locator("#hits").evaluate(el => { el.scrollTop = 600; });
  await page.fill("#query", "Context1");
  assert.equal(await page.locator("#hits").evaluate(el => el.scrollTop), 0);
  assert.equal(await page.textContent("#hit-page"), "1 / 2");
  await page.selectOption("#kind-filter", "file");
  assert.equal(await page.locator("#hits .jump").count(), 0);
  await page.fill("#query", "");
  await page.selectOption("#pkg-filter", "jobs");
  assert.equal(await page.locator("#hits .jump").count(), 2);
});

test("graph tree, filter and navigation keep the focused source and scope in sync", browserTest, async t => {
  const page = await browserMap(t, snapshot);
  await page.evaluate(() => window.switchLanguage("en"));
  await page.click('[data-act="graph"]');
  await page.locator(".tree-name").filter({hasText:"run.go"}).click();
  await page.locator(".tree-name").filter({hasText:"Task.Run"}).click();
  assert.equal(await page.textContent("#detail-name"), "Task.Run");
  await page.locator(".tree-row.current .tree-add").click();
  await page.selectOption(".graph-filter", "路由");
  assert.equal(await page.locator(".cr-card").count(), 2);
  await page.locator(".cr-main").filter({hasText:"Save"}).click();
  assert.equal(await page.textContent("#detail-name"), "Save");
  await page.click("#back");
  assert.equal(await page.textContent("#detail-name"), "Task.Run");
  assert.equal(await page.textContent("#num"), "1");
  assert.equal(await page.inputValue(".graph-filter"), "路由");
});
