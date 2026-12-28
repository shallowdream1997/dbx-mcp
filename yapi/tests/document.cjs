// Offline document workbench regression. No DBX connection, API calls or network.
const assert = require("node:assert/strict");
const path = require("node:path");
const { chromium } = require("playwright");

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ viewport: { width: 1250, height: 860 } });
    const errors = [];
    page.setDefaultTimeout(3500);
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", (route) => {
      errors.push("external request");
      route.abort();
    });
    await page.setContent(
      '<!doctype html><html><body><div id="root" style="width:100%;height:100vh;overflow:auto"></div></body></html>',
    );
    const style = path.join(__dirname, "../ui/style.css");
    await page.addStyleTag({ path: style });
    await page.addStyleTag({ path: path.join(__dirname, "../ui/document.css") });
    await page.addScriptTag({ path: path.join(__dirname, "../ui/document.js") });
    await page.evaluate(() => {
      const schema = {
        type: "object",
        required: ["items"],
        properties: {
          items: {
            type: "array",
            description: "订单明细",
            items: {
              type: "object",
              $$ref: "#/definitions/Order",
              properties: {
                id: { type: "integer", description: "订单编号", example: 7233 },
                paid: { type: "boolean", description: "已支付", default: false },
                status: { type: "string", enum: ["open", "closed"], description: "当前状态" },
              },
            },
          },
          trace: { type: "string", mock: { mock: "@guid" }, description: "追踪 ID" },
        },
      };
      window.docs = {
        _id: 8,
        project_id: 7,
        catid: 3,
        uid: 2,
        username: "Chen",
        title: "批量获取订单",
        method: "POST-COMMENT",
        path: "/orders/{shopId}",
        status: "done",
        add_time: 1750000000,
        up_time: 1750100000,
        api_opened: false,
        url: "https://example.invalid/project/7/interface/api/8",
        tag: ["订单", "批量"],
        revision: "r1",
        desc: '<p>订单支持跨店铺<b>批量</b>查询</p><script>alert(1)</script><img src="https://example.invalid/secret" onerror="window.x=1"><svg><script>alert(2)</script></svg><iframe src="https://example.invalid/"></iframe>',
        req_params: [{ name: "shopId", desc: "店铺 ID", example: "123" }],
        req_query: [
          {
            name: "page",
            example: "1",
            desc: "页码",
            _id: "test-key",
            required: "1",
            other: "retained by server",
          },
        ],
        req_headers: [{ name: "Content-Type", required: "1", value: "application/json" }],
        req_body_type: "json",
        req_body_is_json_schema: true,
        req_body_other: JSON.stringify({
          type: "object",
          properties: { keys: { type: "array", description: "订单 ID 列表", items: { type: "integer" } } },
        }),
        res_body_type: "json",
        res_body_is_json_schema: true,
        res_body: JSON.stringify(schema),
      };
      window.wikiDoc = { project_id: 7, revision: "wiki-r1", markdown: "## 订单", desc: "<h2>订单</h2>" };
      window.calls = [];
      window.ctx = {
        root: document.getElementById("root"),
        project: {
          _id: 7,
          name: "订单",
          basepath: "/v2",
          tag: [{ name: "订单" }, { name: "物流" }],
          switch_notice: true,
        },
        id: 8,
        catid: 3,
        categories: [
          { name: "订单查询", _id: 3 },
          { name: "订单操作", _id: 4 },
        ],
        readOnly: false,
        notify() {},
        saved(id) {
          window.saved = id;
        },
        back: async () => {
          window.leave = await ctx.canLeave();
        },
        api: async (name, args) => {
          calls.push([name, args]);
          switch (name) {
            case "get_interface":
              return docs;
            case "render_markdown":
              return { desc: "<b>临时正文</b>" };
            case "get_project_wiki":
              return wikiDoc;
            case "save_project_wiki":
              wikiDoc.markdown = args.markdown;
              wikiDoc.desc = "<p>新版</p>";
              return { project_id: 7 };
            case "create_interface":
              return { id: 9 };
            case "update_interface":
              if (window.stale) throw Error("文档已更新，请重新读取");
              return { id: 8 };
          }
          throw Error("unsupported");
        },
      };
    });
    const shot = async (name) => {
      if (process.env.YAPI_UI_PREVIEWS)
        await page.screenshot({ path: path.join(process.env.YAPI_UI_PREVIEWS, name + ".png") });
    };
    const open = () => page.evaluate(() => YApiDocument.open(ctx));
    const $ = (s) => page.locator(s),
      click = (s) => $(s).first().click(),
      edit = () => click(".yd-bar [data-mode=edit]"),
      view = () => click(".yd-bar [data-mode=view]");
    const submit = () => click(".yd-bar button.primary");
    await open();
    await shot("preview");
    for (const expected of [
      "Chen",
      "POST-COMMENT",
      "订单查询",
      "批量",
      "店铺 ID",
      "https://example.invalid/mock/7/v2/orders/{shopId}",
      "追踪 ID",
      "当前状态",
      "订单编号",
      "7233",
      "@guid",
      "false",
      "页码",
      "Content-Type",
      "#/definitions/Order",
    ]) {
      assert.ok((await $(".yd").textContent()).includes(expected), expected);
    }
    assert.equal(await $(".yd script,.yd img,.yd iframe,.yd svg").count(), 0);
    await click(".yd-section:last-child [data-mode=sample]");
    assert.match(await $(".yd-section:last-child pre").textContent(), /7233/);
    await click(".yd-section:last-child [data-mode=raw]");
    assert.equal(
      await $(".yd-section:last-child pre").textContent(),
      await page.evaluate(() => docs.res_body),
    );
    await click(".yd-section:last-child [data-mode=fields]");
    await click(".yd-section:last-child .yd-toggle");
    assert.equal(await $(".yd-section:last-child tbody tr:visible").count(), 1);
    await edit();
    await shot("edit");
    assert.equal(await $("[name=method]").inputValue(), "POST-COMMENT");
    assert.equal(await $("[name=switch_notice]").isChecked(), false);
    assert.equal(await $("[name=markdown]").count(), 0);
    await $("[name=title]").fill("订单明细");
    await view();
    await edit();
    await submit();
    assert.deepEqual(await page.evaluate(() => calls.at(-1)), [
      "update_interface",
      { id: 8, project_id: 7, expected_revision: "r1", title: "订单明细" },
    ]);
    await open();
    await edit();
    await page.getByRole("button", { name: "转换为 Markdown 草稿" }).click();
    assert.match(await $("[name=markdown]").inputValue(), /订单支持跨店铺\*\*批量\*\*查询/);
    assert.doesNotMatch(await $("[name=markdown]").inputValue(), /script|onerror|alert/);
    await open();
    await edit();
    await click("[data-mode=req_query]");
    await $("[name=desc]").fill("新的页码");
    await page.getByRole("button", { name: "+ 添加参数" }).click();
    await $("[name=name]").last().fill("sort");
    await submit();
    const query = await page.evaluate(() => calls.at(-1)[1].req_query);
    assert.equal(query[0].desc, "新的页码");
    assert.equal(query[0]._id, "test-key");
    assert.equal(query[1].name, "sort");
    await open();
    await edit();
    await $("[name=path]").fill("/stores/{shopId}/:orderId");
    await click("[data-mode=req_params]");
    assert.equal(await $("[name=name]").last().inputValue(), "orderId");
    await submit();
    assert.equal(await page.evaluate(() => calls.at(-1)[1].req_params[0].desc), "店铺 ID");
    await open();
    await edit();
    await $(".yd-section [data-mode=fields]").last().click();
    await page.getByLabel("id 备注", { exact: true }).fill("订单编号（必填）");
    await page.getByLabel("id 必需", { exact: true }).check();
    await page.getByLabel("id 类型", { exact: true }).selectOption("string");
    await $("[name=switch_notice]").check();
    await submit();
    const schemaUpdate = await page.evaluate(() => calls.at(-1)[1]);
    assert.equal(schemaUpdate.switch_notice, true);
    const items = JSON.parse(schemaUpdate.res_body).properties.items.items;
    assert.deepEqual(items.required, ["id"]);
    assert.equal(items.$$ref, "#/definitions/Order");
    assert.deepEqual(items.properties.id, { type: "string", description: "订单编号（必填）", example: 7233 });
    await open();
    await edit();
    await $("[name=res_body_is_json_schema]").uncheck();
    await $("[name=res_body]").fill(
      '{"id":9223372036854775807,"amount":19.9800,"result":["abc \\\" def",{}]}',
    );
    await page.getByRole("button", { name: "格式化" }).last().click();
    const formatted = await $("[name=res_body]").inputValue();
    assert.ok(
      formatted.includes("9223372036854775807") && formatted.includes("19.9800") && formatted.includes("\n"),
    );
    assert.equal(JSON.parse(formatted).result[0], 'abc " def');
    await submit();
    assert.equal(await page.evaluate(() => calls.at(-1)[1].res_body), formatted);
    await page.evaluate(() => {
      docs.req_body_type = "raw";
      docs.req_body_other = "line\r\nsecond\r\n";
      docs.req_body_is_json_schema = false;
      docs.desc = "<pre>" + "a".repeat(700000) + "</pre>";
    });
    await open();
    assert.equal(await $(".yd-rich pre").evaluate((n) => n.textContent.length), 700000);
    await edit();
    await $("[name=req_body_other]").fill("new\nsecond\n");
    await submit();
    assert.deepEqual(await page.evaluate(() => calls.at(-1)[1]), {
      project_id: 7,
      id: 8,
      expected_revision: "r1",
      req_body_other: "new\r\nsecond\r\n",
    });
    await page.evaluate(() => {
      docs.desc = "";
      window.stale = true;
    });
    await open();
    await edit();
    await $("[name=markdown]").fill("变更");
    await view();
    assert.match(await $(".yd-rich").textContent(), /临时正文/);
    await submit();
    assert.match(await $(".yd-error").textContent(), /已更新/);
    await click(".yd-bar button");
    await click(".yd-question button");
    await page.waitForFunction(() => window.leave === false);
    await click(".yd-bar button");
    await click(".yd-question .yd-remove");
    await page.waitForFunction(() => window.leave);
    await page.evaluate(() => {
      ctx.id = null;
    });
    await open();
    await $("[name=title]").fill("新建");
    await $("[name=path]").fill("/orders");
    await $("[name=method]").fill("POST");
    await submit();
    assert.equal(await page.evaluate(() => window.saved), 9);
    await page.evaluate(() => YApiDocument.wiki(ctx));
    await edit();
    await $("[name=markdown]").fill("新版");
    await submit();
    assert.equal(await $(".yd-rich").textContent(), "新版");
    assert.deepEqual(await page.evaluate(() => calls.find((c) => c[0] === "save_project_wiki")[1]), {
      project_id: 7,
      expected_revision: "wiki-r1",
      markdown: "新版",
    });
    await page.evaluate(() => {
      ctx.id = 8;
      ctx.readOnly = true;
    });
    await open();
    assert.ok(await $(".yd-bar [data-mode=edit]").isDisabled());
    await page.evaluate(() => (document.documentElement.dataset.theme = "dark"));
    for (const width of [350, 640, 900]) {
      await page.setViewportSize({ width, height: 740 });
      assert.ok(await page.evaluate(() => ctx.root.scrollWidth <= innerWidth + 1), "overflow " + width);
    }
    assert.deepEqual(errors, []);
    console.log(
      "PASS: YApi document preview, rich text isolation, schema tree/examples, differential edits, draft conflict, create, Wiki, read-only",
    );
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
