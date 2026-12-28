// Node + Playwright, a temporary DBX data directory and a loopback-only fixture.
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const { createInterface } = require("node:readline");
const engine = require("playwright")[process.env.UI_ENGINE || "chromium"];

(async () => {
  const browser = await engine.launch({
    executablePath: process.env.UI_ENGINE === "webkit" ? process.env.WEBKIT_PATH : process.env.CHROMIUM_PATH,
  });
  const server = spawn("python3", ["-B", path.join(__dirname, "bridge.py"), process.argv[2]], {
    stdio: ["pipe", "pipe", "inherit"],
  });
  const stream = createInterface({ input: server.stdout })[Symbol.asyncIterator]();
  const read = async () => JSON.parse((await stream.next()).value);

  let page,
    errors = [];
  try {
    const { entry, base } = await read();
    let queue = Promise.resolve();
    page = await browser.newPage({
      viewport: { width: 1350, height: 840 },
      locale: "zh-CN",
      timezoneId: "Asia/Shanghai",
    });
    page.setDefaultTimeout(3800);
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route(/^https?:/, (r) => {
      errors.push("Unexpected network request");
      r.abort();
    });
    await page.exposeFunction("invoke", async (method, params) => {
      const next = queue.then(() => {
        server.stdin.write(JSON.stringify({ method, params }) + "\n");
        return read();
      });
      queue = next;
      const reply = await next;
      if (reply.error) throw Error(reply.error.message);
      return reply.result;
    });
    await page.addInitScript(() => {
      window.dbxPlugin = {
        ready: Promise.resolve(),
        context: { connectionId: "sample", name: "YApi 演示" },
        invoke: window.invoke,
        onContext: (cb) => (window.setContext = cb),
      };
    });
    await page.goto(entry);
    const byText = (name) => page.getByText(name, { exact: true }).filter({ visible: true }).first();
    const click = (name) => byText(name).click();
    const wait = (name) => byText(name).waitFor();
    const tab = (name) => page.locator("#tabs button").filter({ hasText: name }).click();
    const shot = async (name) => {
      if (!process.env.SCREEN_DIR) return;
      fs.mkdirSync(process.env.SCREEN_DIR, { recursive: true });
      await page.evaluate(() => document.fonts.ready);
      const size = page.viewportSize();
      if (name === "preview" || name === "edit") {
        const height = await page.locator(".yd").evaluate((e) => e.scrollHeight + e.getBoundingClientRect().top + 12);
        await page.setViewportSize({ ...size, height: Math.ceil(height) });
      }
      await page.screenshot({ path: path.join(process.env.SCREEN_DIR, name + ".png") });
      await page.setViewportSize(size);
    };
    const jump = async (target) => {
      await page.fill("#jump-target", target);
      await page.press("#jump-target", "Enter");
    };
    await page.locator(".y-card").first().waitFor();
    await page.selectOption("#group", "781");
    await wait("订单服务");
    await shot("projects");
    await page.locator(".y-card").filter({ hasText: "订单服务" }).click();
    await wait("分页查询订单");
    assert.equal(await page.locator(".y-table tbody tr").count(), 13);
    assert.equal(await page.locator(".y-open").nth(1).textContent(), "是");
    await shot("interfaces");
    await tab("接口分类");
    await wait("编辑分类");
    await shot("categories");
    await click("编辑分类");
    assert.equal(await page.inputValue("#category-form input"), "订单查询");
    await page.click("#category-cancel");
    await click("订单查询");
    await wait("共 3 条");
    await page.fill(".y-toolbar input", "page");
    await wait("共 1 条");
    await click("分页查询订单");
    await wait("实付金额");
    await shot("preview");
    await click("编辑");
    await page.waitForSelector('input[name="title"]');
    await shot("edit");
    await page.fill('input[name="title"]', "按页查询订单");
    await click("保存到 YApi");
    await wait("基本信息");
    await wait("按页查询订单");
    await click("← 返回");
    await wait("共 1 条");
    await click("重置");
    await click("按页查询订单");
    await wait("实付金额");
    await jump("999");
    await page.locator("#banner").waitFor();
    await click("编辑");
    await page.fill('input[name="title"]', "分页查询订单");
    await click("保存到 YApi");
    await wait("基本信息");
    await tab("成员管理");
    await wait("陈晨");
    await shot("members");
    await click("分组成员");
    await wait("杨青");
    await tab("设置");
    await wait("项目配置");
    await shot("settings");
    await click("环境配置");
    assert.ok(
      (await page.locator('[value="本地开发"]').count()) ||
        (await page.locator("input").evaluateAll((a) => a.some((i) => i.value === "本地开发"))),
    );
    await tab("项目 Wiki");
    await wait("服务简介");
    await tab("动态");
    await wait("林晓 更新了订单文档");
    await page.click("#permissions-open");
    await page.locator("#permissions fieldset").first().waitFor();
    assert.equal(await page.locator("#permissions fieldset input").count(), 9);
    assert.equal(await page.locator("#permissions fieldset input:checked").count(), 6);
    await page.click("#audit-tab");
    await wait("暂无调用记录");
    await page.click("#permissions-close");
    await jump(base + "/group/769");
    await page.locator(".y-title").filter({ hasText: "我的项目" }).waitFor();
    await jump(base + "/project/12/interface/api/cat_23");
    await wait("共 4 条");
    await jump(base + "/project/12/interface/api/100");
    await wait("实付金额");
    await jump("https://unrelated.example.test/project/12");
    await wait("请粘贴当前 YApi 站点的链接");
    await jump("12");
    await wait("共 13 条");
    await page.setViewportSize({ width: 390, height: 815 });
    await page.emulateMedia({ colorScheme: "dark" });
    await shot("small");
    assert.ok(await page.evaluate(() => document.body.scrollWidth <= innerWidth));
    await page.evaluate(() => window.setContext({ connectionId: "readonly", name: "只读" }));
    await wait("只读连接");
    await jump("12");
    await wait("共 13 条");
    assert.equal(await page.locator(".y-toolbar .primary").isDisabled(), true);
    await click("分页查询订单");
    await wait("实付金额");
    assert.ok(await byText("编辑").isDisabled());
    await page.click("#permissions-open");
    await page.locator("#permissions fieldset").first().waitFor();
    assert.equal(await page.locator("#permissions fieldset input:disabled").count(), 3);
    assert.deepEqual(errors, []);
    console.log(
      "PASS: packaged workbench navigation, same-origin links, filters, detail, save, failed navigation, members, settings, Wiki, logs, permissions, narrow and read-only",
    );
  } catch (e) {
    console.error(errors, await page?.evaluate(() => document.body.innerText.slice(0, 550)));
    throw e;
  } finally {
    server.stdin.end();
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
