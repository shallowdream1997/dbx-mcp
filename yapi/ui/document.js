"use strict";

// Each open document owns its DOM and draft. A late response can only update
// the detached document that requested it, never the next interface or project.
window.YApiDocument = (() => {
  function el(tag, cls, text) {
    const node = document.createElement(tag);
    if (cls) node.className = cls;
    if (text != null) node.textContent = text;
    return node;
  }
  function button(text, click, cls) {
    const node = el("button", cls, text);
    node.type = "button";
    node.onclick = click;
    return node;
  }
  function row(...children) {
    const node = el("div", "yd-row");
    node.append(...children);
    return node;
  }
  const spacer = () => el("span", "spacer");
  const hint = (text) => el("span", "yd-hint", text);
  const list = (value) => (Array.isArray(value) ? value : []);
  const yes = (value) => [true, "true", "1", 1].includes(value);
  const str = (value) => (value == null ? "" : typeof value === "object" ? JSON.stringify(value) : String(value));
  const display = (value) => str(value) || "—";
  const errorText = (err) => err?.detail || err?.message || String(err);
  const date = (value) =>
    !value
      ? "—"
      : /^\d{10,13}$/.test(value)
        ? new Date(Number(value) * (String(value).length === 10 ? 1000 : 1)).toLocaleString("sv-SE")
        : str(value);
  const tag = (text, tone = "") => el("span", "yd-chip " + tone, text);
  const statuses = { done: "已完成", undone: "未完成" };
  const methodNames = ["GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS", "CONNECT", "TRACE"];
  const paramTitles = {
    req_params: "路径参数",
    req_query: "Query",
    req_headers: "Headers",
    req_body_form: "Body · form",
  };
  const paramLabels = {
    name: "参数名称",
    type: "类型",
    value: "参数值",
    required: "是否必须",
    example: "示例",
    desc: "备注",
  };
  const paramKeys = {
    req_params: ["name", "example", "desc"],
    req_query: ["name", "required", "value", "example", "desc"],
    req_headers: ["name", "value", "required", "example", "desc"],
    req_body_form: ["name", "type", "required", "value", "example", "desc"],
  };

  function copy(text) {
    const b = button(
      "复制",
      async () => {
        const previous = b.textContent;
        try {
          await navigator.clipboard.writeText(text);
        } catch {
          const temp = el("textarea", "yd-clip");
          temp.value = text;
          b.parentNode?.append(temp);
          temp.select();
          let ok = false;
          try {
            ok = document.execCommand("copy");
          } catch {
            /* Host blocked clipboard access. */
          }
          temp.remove();
          if (!ok) {
            b.textContent = "请手动复制";
            return;
          }
        }
        b.textContent = "已复制";
        setTimeout(() => {
          b.textContent = previous;
        }, 1500);
      },
      "link yd-copy",
    );
    return b;
  }

  function picker(items, active, change) {
    const tabs = el("div", "yd-picker");
    for (const [key, label] of items) {
      const control = button(label, () => {
        for (const b of tabs.children) b.setAttribute("aria-pressed", String(b === control));
        change(key);
      });
      control.setAttribute("aria-pressed", String(key === active));
      control.dataset.mode = key;
      tabs.append(control);
    }
    return tabs;
  }

  function section(parent, title) {
    const box = el("section", "yd-section");
    box.append(el("h2", "yd-title", title));
    parent.append(box);
    return box;
  }

  function table(parent, columns) {
    const wrap = el("div", "yd-table");
    const t = el("table");
    const header = t.createTHead().insertRow();
    for (const name of columns) header.append(el("th", "", name));
    wrap.append(t);
    parent.append(wrap);
    return t.createTBody();
  }

  // Parse only in an inert template. Rebuild a small set of presentational
  // elements without any URLs, inline styles, event handlers or active content.
  const tags = new Set(
    "p br h1 h2 h3 h4 h5 h6 strong b em i s del u sub sup ul ol li pre code blockquote table thead tbody tfoot tr th td hr div span mark ins kbd details summary".split(
      " ",
    ),
  );
  const blocked = new Set(
    "script style template iframe embed object svg math canvas audio video source noscript".split(" "),
  );
  function rich(html) {
    const source = el("template"),
      root = el("div", "yd-rich");
    source.innerHTML = html;
    const pending = [[source.content, root]];
    while (pending.length) {
      const [from, into] = pending.pop();
      for (const n of from.childNodes) {
        if (n.nodeType === Node.TEXT_NODE) {
          into.append(n.data);
          continue;
        }
        const name = n.localName;
        if (n.nodeType !== Node.ELEMENT_NODE || blocked.has(name)) continue;
        if (name === "img") {
          into.append(hint("〔图片 · " + (n.getAttribute("alt") || "请在原文查看") + "〕"));
          continue;
        }
        const dest = el(tags.has(name) ? name : "span");
        if (name === "td" || name === "th") {
          dest.colSpan = Math.min(n.colSpan || 1, 100);
          dest.rowSpan = Math.min(n.rowSpan || 1, 100);
        }
        into.append(dest);
        if (name === "a" && n.getAttribute("href")) {
          dest.className = "yd-anchor";
          into.append(hint(" (" + n.getAttribute("href") + ")"));
        }
        pending.push([n, dest]);
      }
    }
    return root;
  }

  // Start a Markdown draft only on explicit request, from sanitized text.
  function legacyMarkdown(node, depth = 0) {
    if (node.nodeType === Node.TEXT_NODE || depth > 64) return node.textContent.replace(/[\\*_`~\[\]<>#|]/g, "\\$&");
    const name = node.localName;
    if (name === "pre" || name === "code") {
      const text = node.textContent;
      const width = (text.match(/`+/g) || []).reduce(
        (size, match) => Math.max(size, match.length + 1),
        name === "pre" ? 3 : 1,
      );
      const fence = "`".repeat(width);
      return name === "pre" ? "\n\n" + fence + "\n" + text + "\n" + fence + "\n\n" : fence + text + fence;
    }
    const text = Array.from(node.childNodes, (n) => legacyMarkdown(n, depth + 1)).join("");
    if (/^h[1-6]$/.test(name)) return "\n\n" + "#".repeat(Number(name[1])) + " " + text + "\n\n";
    switch (name) {
      case "br":
        return "  \n";
      case "li":
        return "- " + text.trim() + "\n";
      case "b":
      case "strong":
        return "**" + text + "**";
      case "i":
      case "em":
        return "*" + text + "*";
      case "blockquote":
        return "\n\n> " + text.trim().replace(/\n/g, "\n> ") + "\n\n";
      case "th":
      case "td":
        return text + "\t";
      case "tr":
        return text.trim() + "  \n";
      case "p":
      case "ol":
      case "ul":
      case "div":
        return text + "\n\n";
      default:
        return text;
    }
  }
  function remarks(box, ctx, data, original) {
    const source = data.markdown || "";
    const cached = source === (original.markdown || "") ? data.desc : "";
    if (!source && !cached) {
      box.append(hint("暂无内容"));
      return;
    }
    const content = el("div");
    const controls = picker(
      [
        ["view", "正文"],
        ["raw", source ? "Markdown" : "HTML 原文"],
      ],
      "view",
      render,
    );
    box.append(row(controls, spacer(), copy(source || cached)), content);
    let rendered,
      sequence = 0;
    async function render(mode) {
      const token = ++sequence;
      if (mode === "raw") return content.replaceChildren(el("pre", "yd-code", source || cached));
      if (!rendered) {
        content.replaceChildren(hint("正在生成预览…"));
        try {
          const html = cached || (await ctx.api("render_markdown", { markdown: source })).desc;
          if (token !== sequence || !box.isConnected) return;
          rendered = html ? rich(html) : el("pre", "yd-code", source);
        } catch {
          rendered = el("pre", "yd-code", source);
        }
      }
      if (token === sequence) content.replaceChildren(rendered);
    }
    render("view");
  }

  function showParams(parent, key, values) {
    if (!values.length) return;
    parent.append(el("h3", "", paramTitles[key]));
    const keys = paramKeys[key].filter(
      (k) => k !== "value" || key === "req_headers" || values.some((v) => v[k] != null && v[k] !== ""),
    );
    const body = table(
      parent,
      keys.map((k) => paramLabels[k]),
    );
    for (const item of values) {
      const tr = body.insertRow();
      for (const k of keys) {
        const td = tr.insertCell();
        if (k === "required" && item[k] != null) td.append(yes(item[k]) ? tag("是", "yd-required") : hint("否"));
        else td.textContent = display(item[k]);
      }
    }
  }

  function schemaInfo(node) {
    const terms = [
      ["example", "示例"],
      ["examples", "示例"],
      ["enum", "枚举"],
      ["mock", "Mock"],
      ["format", "格式"],
      ["minimum", "最小值"],
      ["maximum", "最大值"],
      ["minLength", "最短"],
      ["maxLength", "最长"],
      ["minItems", "最少元素"],
      ["maxItems", "最多元素"],
      ["pattern", "正则"],
      ["$ref", "引用"],
      ["$$ref", "引用"],
      ["uniqueItems", "唯一元素"],
      ["const", "常量"],
      ["additionalProperties", "附加属性"],
    ];
    return terms
      .filter(([key]) => Object.hasOwn(node, key))
      .map(([key, label]) => label + " " + str(key === "mock" ? (node.mock?.mock ?? node.mock) : node[key]))
      .join("\n");
  }

  function schemaRows(root) {
    const rows = [];
    function visit(node, key, depth, required, parent) {
      if (rows.length >= 3000 || depth > 50) return;
      const valid = node != null && typeof node === "object" && !Array.isArray(node);
      if (!valid) node = {};
      const type = node.type ?? (node.properties ? "object" : node.items ? "array" : "");
      const item = { node, key, type, depth, required, parent, valid, open: true };
      rows.push(item);
      for (const [name, child] of Object.entries(node.properties || {})) {
        visit(child, name, depth + 1, list(node.required).includes(name), item);
      }
      if (node.items && !Array.isArray(node.items)) visit(node.items, "[]", depth + 1, null, item);
      for (const option of ["items", "oneOf", "allOf", "anyOf"]) {
        list(node[option]).forEach((child, i) => visit(child, option + "[" + i + "]", depth + 1, null, item));
      }
      item.branch = rows.at(-1) !== item;
    }
    visit(root, "根节点", 0, null, null);
    return rows;
  }

  // Only call after JSON.parse. Format tokens instead of the parsed value so
  // long IDs, decimals, escaped strings and repeated keys remain exact.
  function layoutJSON(source, pretty = true) {
    const tokens = source.match(/"(?:[^"\\]|\\.)*"|[^"{}\[\]\s:,]+|[{}\[\]:,]/g) || [];
    if (!pretty) return tokens.join("");
    let depth = 0;
    const indent = () => "\n" + "  ".repeat(Math.min(depth, 64));
    return tokens
      .map((token, i) => {
        if (token === "[" || token === "{") {
          depth++;
          return token + (["]", "}"].includes(tokens[i + 1]) ? "" : indent());
        }
        if (token === "]" || token === "}") {
          depth--;
          return (["[", "{"].includes(tokens[i - 1]) ? "" : indent()) + token;
        }
        return token === "," ? token + indent() : token === ":" ? ": " : token;
      })
      .join("");
  }

  function schemaTable(value, update) {
    const box = el("div");
    const body = table(box, ["名称", "类型", "是否必须", "默认值", "备注", "其他信息"]);
    const rows = schemaRows(value);
    function refresh() {
      for (const item of rows) {
        item.tr.hidden = !!item.parent && (item.parent.tr.hidden || !item.parent.open);
        if (item.toggle) {
          item.toggle.textContent = item.open ? "▾" : "▸";
          item.toggle.setAttribute("aria-expanded", String(item.open));
        }
      }
    }
    for (const item of rows) {
      const { node, key, type, depth, required } = item;
      const tr = (item.tr = body.insertRow());
      const cell = tr.insertCell();
      const path = row();
      path.style.paddingLeft = Math.min(12, depth) * 15 + "px";
      if (item.branch) {
        item.toggle = button(
          "",
          () => {
            item.open = !item.open;
            refresh();
          },
          "yd-toggle",
        );
        item.toggle.setAttribute("aria-label", "展开或折叠 " + key);
        path.append(item.toggle);
      } else path.append(el("span", "yd-leaf"));
      path.append(el("code", "", key));
      cell.append(path);
      const typeCell = tr.insertCell(),
        requiredCell = tr.insertCell();
      const canEdit = update && item.valid;
      const primitives = ["string", "number", "integer", "boolean", "null"];
      if (canEdit && !item.branch && primitives.includes(type)) {
        const input = dropdown(
          "schema_type",
          type,
          primitives.map((t) => [t, t]),
          (v) => {
            node.type = v;
            update();
          },
        );
        input.setAttribute("aria-label", key + " 类型");
        typeCell.append(input);
      } else typeCell.append(tag(Array.isArray(type) ? type.join(" | ") : display(type)));
      if (
        canEdit &&
        required != null &&
        (item.parent.node.required == null || Array.isArray(item.parent.node.required))
      ) {
        const parent = item.parent.node;
        const input = check("schema_required", "必需", required, (yes) => {
          parent.required = yes ? [...list(parent.required), key] : parent.required.filter((name) => name !== key);
          if (!parent.required.length) delete parent.required;
          update();
        });
        input.firstChild.setAttribute("aria-label", key + " 必需");
        requiredCell.append(input);
      } else requiredCell.append(required ? tag("是", "yd-required") : hint(required == null ? "—" : "否"));
      tr.insertCell().textContent = Object.hasOwn(node, "default") ? JSON.stringify(node.default) : "—";
      const descCell = tr.insertCell();
      if (canEdit && (node.description == null || typeof node.description === "string")) {
        const desc = control(
          "schema_description",
          node.description,
          (v) => {
            node.description = v;
            update();
          },
          true,
        );
        desc.rows = 1;
        desc.placeholder = node.title || "备注";
        desc.setAttribute("aria-label", key + " 备注");
        descCell.append(desc);
      } else descCell.textContent = display(node.description || node.title);
      tr.insertCell().textContent = schemaInfo(node) || "—";
    }
    refresh();
    if (rows.length >= 3000 || rows.some((r) => r.depth === 50))
      box.append(hint("字段过多或层级过深，完整结构请查看源码。"));
    return box;
  }

  // Structural samples only. Never execute mock expressions or load external references.
  function sample(node, depth = 0) {
    if (!node || depth > 40) return null;
    for (const field of ["example", "default", "const"]) if (Object.hasOwn(node, field)) return node[field];
    if (node.examples?.length) return node.examples[0];
    if (node.enum?.length) return node.enum[0];
    if (node.mock) return node.mock.mock ?? node.mock;
    if (node.properties)
      return Object.fromEntries(Object.entries(node.properties).map(([k, v]) => [k, sample(v, depth + 1)]));
    if (node.items) return [sample(Array.isArray(node.items) ? node.items[0] : node.items, depth + 1)];
    return { boolean: false, string: "", object: {}, integer: 0, number: 0, array: [] }[node.type] ?? null;
  }

  function showBody(parent, title, value, type, isSchema) {
    const source = str(value);
    const head = row(el("h3", "", title), tag(isSchema ? "JSON Schema" : type || "raw"), spacer());
    parent.append(head);
    if (!source) {
      parent.append(hint(type === "file" ? "文件上传" : "暂无内容"));
      return;
    }
    let parsed;
    if (type === "json" || isSchema) {
      try {
        parsed = JSON.parse(source);
      } catch {
        /* Show the exact text for JSON5 and non-standard examples. */
      }
    }
    const schema = isSchema && parsed && typeof parsed === "object" && !Array.isArray(parsed);
    const modes = schema
      ? [
          ["fields", "字段"],
          ["sample", "结构示例"],
          ["raw", "源码"],
        ]
      : parsed !== undefined
        ? [
            ["pretty", "格式化"],
            ["raw", "源码"],
          ]
        : [["raw", "原文"]];
    const target = el("div");
    const views = new Map();
    const actions = row();
    head.append(actions);
    if (modes.length > 1) head.insertBefore(picker(modes, modes[0][0], show), actions);
    parent.append(target);
    function show(mode) {
      if (!views.has(mode)) {
        let text = source;
        if (mode === "fields") views.set(mode, schemaTable(parsed));
        else {
          try {
            if (mode === "pretty") text = layoutJSON(source);
            if (mode === "sample") text = JSON.stringify(sample(parsed), null, 2);
          } catch {
            text = source;
          }
          const pre = el("pre", "yd-code", text);
          pre.tabIndex = 0;
          views.set(mode, pre);
        }
      }
      const node = views.get(mode);
      actions.replaceChildren(copy(mode === "fields" ? source : node.textContent));
      target.replaceChildren(node);
    }
    show(modes[0][0]);
  }

  function preview(root, ctx, doc, original, wiki) {
    const { project } = ctx;
    const base = str(doc.baseUrl || ctx.baseUrl || doc.url?.split("/project/")[0]).replace(/\/+$/, "");
    if (wiki) {
      const box = section(root, "项目 Wiki");
      if (doc.up_time) box.append(hint([doc.username, date(doc.up_time)].filter(Boolean).join(" · ")));
      remarks(box, ctx, doc, original);
      return;
    }
    const info = section(root, "基本信息");
    const meta = el("dl", "yd-meta");
    function add(key, val, span = false) {
      const pair = el("div", span ? "yd-wide" : "");
      const dd = el("dd");
      dd.append(val instanceof Node ? val : display(val));
      pair.append(el("dt", "", key), dd);
      meta.append(pair);
    }
    const cat = ctx.categories.find((c) => String(c._id) === String(doc.catid));
    add("接口名称", doc.title);
    add("创建人", doc.username || doc.uid);
    add("状态", tag(statuses[doc.status] || doc.status || "未完成", doc.status === "done" ? "yd-done" : "yd-warn"));
    add("更新时间", date(doc.up_time));
    add("接口分类", cat?.name || doc.catid);
    if (doc.add_time) add("创建时间", date(doc.add_time));
    if (doc.edit_username) add("最后编辑", doc.edit_username);
    if (list(doc.tag).length) add("Tag", row(...doc.tag.map((t) => tag(t))), true);
    const route = str(project.basepath).replace(/\/$/, "") + str(doc.path);
    const method = tag(doc.method, doc.method === "GET" ? "yd-done" : doc.method === "DELETE" ? "yd-required" : "");
    add("接口路径", row(method, el("code", "", route), copy(route)), true);
    if (base) {
      const mock = base + "/mock/" + project._id + route;
      const flags = [project.is_mock_open && "全局 Mock", project.strice && "严格模式"].filter(Boolean);
      add("Mock 地址", row(el("code", "yd-anchor", mock), copy(mock), hint(flags.join(" · "))), true);
    }
    if (doc.custom_field_value) add(project.custom_field?.name || "自定义字段", doc.custom_field_value, true);
    if (doc.api_opened != null) add("开放接口", yes(doc.api_opened) ? "是" : "否");
    info.append(meta);
    if (doc.desc || doc.markdown || original.markdown) remarks(section(root, "备注"), ctx, doc, original);
    const req = section(root, "请求参数");
    for (const key of ["req_params", "req_headers", "req_query"]) showParams(req, key, list(doc[key]));
    if (doc.req_body_type === "form") showParams(req, "req_body_form", list(doc.req_body_form));
    else if (doc.req_body_other || doc.req_body_type === "file") {
      showBody(
        req,
        "Body",
        doc.req_body_other,
        doc.req_body_type,
        doc.req_body_type === "json" && yes(doc.req_body_is_json_schema),
      );
    }
    if (req.children.length === 1) req.append(hint("无请求参数"));
    const res = section(root, "返回数据");
    showBody(
      res,
      "Response",
      doc.res_body,
      doc.res_body_type,
      doc.res_body_type === "json-schema" || (doc.res_body_type === "json" && yes(doc.res_body_is_json_schema)),
    );
  }

  function control(name, initial, change, multiline = false) {
    const input = el(multiline ? "textarea" : "input");
    input.name = name;
    input.spellcheck = false;
    input.autocomplete = "off";
    input.autocapitalize = "off";
    const raw = str(initial);
    input.value = raw;
    if (multiline) input.rows = 2;
    input.oninput = () => {
      let val = input.value;
      if (multiline && raw.includes("\r")) {
        const breaks = raw.match(/\r\n?|\n/g);
        let i = 0;
        val = val.replace(/\n/g, () => breaks[i++] || breaks[0]);
      }
      change(val);
    };
    return input;
  }
  function dropdown(name, initial, options, change) {
    const select = el("select");
    select.name = name;
    for (const [key, label] of options) select.add(new Option(label, key));
    if (![...select.options].some((opt) => opt.value === str(initial)))
      select.add(new Option(initial || "未指定", str(initial)));
    select.value = str(initial);
    select.onchange = () => change(select.value);
    return select;
  }
  function label(title, node, cls = "") {
    const field = el("label", "yd-field " + cls);
    field.append(hint(title), node);
    return field;
  }
  function check(name, title, value, change) {
    const input = el("input");
    input.type = "checkbox";
    input.name = name;
    input.checked = yes(value);
    input.onchange = () => change(input.checked);
    const wrap = el("label", "yd-check");
    wrap.append(input, el("span", "", title));
    return wrap;
  }
  function sourceInput(name, value, set) {
    const input = control(name, value, set, true);
    input.rows = Math.min(24, Math.max(7, str(value).split("\n", 25).length + 1));
    input.className = "yd-source";
    input.setAttribute(
      "aria-label",
      { req_body_other: "请求正文", res_body: "返回正文", markdown: "Markdown 正文" }[name],
    );
    return input;
  }
  function paramEditor(box, key, draft, set) {
    const fields = paramKeys[key];
    const path = key === "req_params";
    const values = list(draft[key]);
    function render(next) {
      set(key, next);
      paramEditor(box, key, draft, set);
    }
    box.replaceChildren();
    if (!path) {
      const add = button("+ 添加参数", () => {
        const entry = { name: "", required: "1" };
        if (key === "req_body_form") entry.type = "text";
        render([...list(draft[key]), entry]);
        [...box.querySelectorAll('input[name="name"]')].at(-1)?.focus();
      });
      box.append(row(el("b", "", paramTitles[key]), spacer(), add));
    }
    if (!values.length) {
      if (path) box.append(hint("路径中使用 {id} 或 :id 后，可在此填写参数示例和说明。"));
      return;
    }
    const body = table(box, [...fields.map((f) => paramLabels[f]), ...(path ? [] : ["操作"])]);
    body.parentNode.classList.add("yd-params");
    values.forEach((v, i) => {
      const tr = body.insertRow();
      for (const field of fields) {
        function update(value) {
          const next = draft[key].slice();
          next[i] = { ...next[i], [field]: value };
          set(key, next);
        }
        let input;
        if (field === "type")
          input = dropdown(
            field,
            v.type || "text",
            [
              ["text", "text"],
              ["file", "file"],
            ],
            update,
          );
        else if (field === "required")
          input = dropdown(
            field,
            v.required ?? "1",
            [
              ["1", "必需"],
              ["0", "非必需"],
            ],
            update,
          );
        else input = control(field, v[field], update, ["example", "desc", "value"].includes(field));
        input.setAttribute("aria-label", paramTitles[key] + " " + (i + 1) + " " + paramLabels[field]);
        if (path && field === "name") input.readOnly = true;
        tr.insertCell().append(input);
      }
      if (!path) {
        const remove = button("移除", () => render(draft[key].filter((_, n) => n !== i)), "link yd-remove");
        tr.insertCell().append(remove);
      }
    });
  }

  function editorBody(box, request, draft, set) {
    const key = request ? "req_body_type" : "res_body_type";
    const flag = request ? "req_body_is_json_schema" : "res_body_is_json_schema";
    const field = request ? "req_body_other" : "res_body";
    const types = request ? ["form", "json", "file", "raw", "text"] : ["json", "raw", "text", "xml", "json-schema"];
    const type = dropdown(
      key,
      draft[key],
      types.map((t) => [t, t]),
      (value) => {
        set(key, value);
        render();
      },
    );
    type.setAttribute("aria-label", request ? "请求类型" : "返回类型");
    const bar = row(type),
      pane = el("div", "yd-stack");
    box.append(bar, pane);
    function render(mode) {
      bar.replaceChildren(type);
      pane.replaceChildren();
      if (type.value === "form") return paramEditor(pane, "req_body_form", draft, set);
      if (type.value === "file") pane.append(hint("文件上传，填写文件说明或示例。"));
      if (type.value === "json")
        bar.append(
          check(flag, "JSON Schema", draft[flag], (v) => {
            set(flag, v);
            render();
          }),
        );
      const schema = type.value === "json-schema" || (type.value === "json" && draft[flag]);
      const source = str(draft[field]);
      if (!mode && schema && source.length < 256000) {
        // Open lossless schemas in the field editor. Retain the original
        // text for noncanonical numbers, duplicate keys and unusual escapes.
        try {
          const value = JSON.parse(source);
          if (
            value &&
            !Array.isArray(value) &&
            typeof value === "object" &&
            JSON.stringify(value) === layoutJSON(source, false)
          )
            mode = "fields";
        } catch {
          /* Invalid / JSON5 source remains editable as text. */
        }
      }
      mode ||= "raw";
      if (schema)
        bar.append(
          picker(
            [
              ["raw", "源码"],
              ["fields", "字段编辑"],
            ],
            mode,
            render,
          ),
        );
      const error = hint("");
      error.setAttribute("role", "alert");
      if (mode === "fields") {
        try {
          const value = JSON.parse(source);
          if (!value || typeof value !== "object" || Array.isArray(value)) throw Error();
          const compact = layoutJSON(source, false);
          if (JSON.stringify(value) !== compact) {
            pane.append(hint("此结构含重复键、特殊数值或转义内容，请在源码中编辑以保留原始值。"));
            return;
          }
          const formatted = source.includes("\n");
          const table = schemaTable(value, () => {
            let next = JSON.stringify(value);
            if (next === compact) next = source;
            else if (formatted) next = layoutJSON(next).replace(/\n/g, source.includes("\r\n") ? "\r\n" : "\n");
            set(field, next);
          });
          pane.append(hint("可调整基础类型、必需和备注。其他修改请切换到源码。"), table);
        } catch {
          pane.append(hint("请先在源码中填写有效的 JSON Schema 对象。"));
        }
        return;
      }
      const input = sourceInput(field, source, (v) => {
        error.textContent = "";
        set(field, v);
      });
      if (schema || type.value === "json")
        bar.append(
          button(
            "格式化",
            () => {
              try {
                const value = draft[field];
                JSON.parse(value);
                set(field, layoutJSON(value).replace(/\n/g, value.includes("\r\n") ? "\r\n" : "\n"));
                render();
              } catch {
                error.textContent = "仅能格式化有效的标准 JSON。";
              }
            },
            "link",
          ),
          error,
        );
      pane.append(input);
    }
    render();
  }

  function edit(root, ctx, draft, set, wiki) {
    const { project, categories } = ctx;
    const custom = project.custom_field;
    function field(key, title, wide = false) {
      return label(
        title,
        control(key, draft[key], (v) => set(key, v)),
        wide ? "yd-wide" : "",
      );
    }
    if (!wiki) {
      const grid = el("div", "yd-grid");
      section(root, "基本设置").append(grid);
      const category = dropdown(
        "catid",
        draft.catid,
        categories.map((c) => [c._id, c.name]),
        (v) => set("catid", Number(v)),
      );
      grid.append(field("title", "接口名称"), label("选择分类", category));
      const method = control("method", draft.method, (v) => set("method", v));
      const choices = el("datalist");
      choices.id = "yd-methods";
      for (const name of new Set([...methodNames, draft.method])) choices.append(new Option(name, name));
      method.setAttribute("list", choices.id);
      method.setAttribute("aria-label", "HTTP 方法");
      const path = control("path", draft.path, (v) => {
        set("path", v);
        syncPathParams();
      });
      path.placeholder = "/orders/{id}";
      path.setAttribute("aria-label", "接口路径");
      const prefix = str(project.basepath).replace(/\/$/, "");
      const route = row(method, choices, ...(prefix ? [hint(prefix)] : []), path);
      route.classList.add("yd-path");
      grid.append(label("接口路径", route, "yd-wide"));
      const tags = control("tag", list(draft.tag).join(", "), (v) =>
        set("tag", [
          ...new Set(
            v
              .split(/[,，]/)
              .map((s) => s.trim())
              .filter(Boolean),
          ),
        ]),
      );
      tags.placeholder = "多个标签以逗号分隔";
      const chooser = dropdown("status", draft.status, Object.entries(statuses), (v) => set("status", v));
      grid.append(label("Tag", tags), label("状态", chooser));
      if (list(project.tag).length) {
        const available = row(hint("项目标签"));
        for (const item of project.tag) {
          const name = typeof item === "string" ? item : item.name;
          if (!name) continue;
          const choose = button(
            name,
            () => {
              if (!list(draft.tag).includes(name)) set("tag", [...list(draft.tag), name]);
              tags.value = draft.tag.join(", ");
            },
            "yd-chip",
          );
          choose.title = item.desc || name;
          available.append(choose);
        }
        available.classList.add("yd-wide");
        grid.append(available);
      }
      if (custom?.enable || draft.custom_field_value)
        grid.append(field("custom_field_value", custom?.name || "自定义字段", true));
      const req = section(root, "请求参数设置");
      const panels = el("div", "yd-stack");
      const bodyActive =
        list(draft.req_body_form).length ||
        draft.req_body_other ||
        !["GET", "HEAD", "OPTIONS"].includes(draft.method);
      const tabs = [
        ["body", "Body"],
        ["req_query", "Query"],
        ["req_headers", "Headers"],
        ["req_params", "路径参数"],
      ];
      const active = bodyActive ? "body" : "req_query";
      const controls = picker(tabs, active, show);
      function show(tab) {
        panels.replaceChildren();
        if (tab === "body") editorBody(panels, true, draft, set);
        else paramEditor(panels, tab, draft, set);
      }
      const paramCache = new Map();
      function syncPathParams() {
        for (const p of list(draft.req_params)) paramCache.set(p.name, p);
        const names = [...draft.path.split("?")[0].matchAll(/(?:^|\/):([\w-]+)|\{([^/{}]+)\}/g)].map(
          (m) => m[1] || m[2],
        );
        set(
          "req_params",
          [...new Set(names)].map((name) => paramCache.get(name) || { name, desc: "" }),
        );
        if (controls.querySelector('[data-mode="req_params"]').getAttribute("aria-pressed") === "true")
          show("req_params");
      }
      req.append(controls, panels);
      show(active);
      editorBody(section(root, "返回数据设置"), false, draft, set);
    }
    const notes = section(root, wiki ? "编写项目 Wiki" : "备注");
    function writeNotes() {
      notes.append(
        hint("Markdown · 在预览中检查排版"),
        sourceInput("markdown", draft.markdown, (v) => set("markdown", v)),
      );
    }
    if (!draft.markdown && draft.desc) {
      const legacy = el("div", "yd-stack");
      notes.append(legacy);
      const text = rich(draft.desc);
      legacy.append(
        hint("原文只有 HTML。编辑其他字段会保留原文。转换后仅保留文字和基础格式，保存前请核对预览。"),
        row(
          button("转换为 Markdown 草稿", () => {
            set("markdown", legacyMarkdown(text).trim());
            legacy.remove();
            writeNotes();
          }),
        ),
        text,
      );
    } else writeNotes();
    if (!wiki) {
      const other = section(root, "其他");
      other.append(
        row(
          check("switch_notice", "保存时通知项目成员", draft.switch_notice, (v) => set("switch_notice", v)),
          check("api_opened", "开放接口", draft.api_opened, (v) => set("api_opened", v)),
        ),
        hint("项目消息通知默认" + (yes(project.switch_notice) ? "开启" : "关闭") + "。本次保存仅在勾选通知时发送。"),
      );
    }
  }

  function confirmDiscard(container) {
    return new Promise((resolve) => {
      const dialog = el("dialog", "yd-question");
      dialog.append(
        el("b", "", "离开当前文档？"),
        el("p", "", "尚未保存的修改将丢失。"),
        row(
          spacer(),
          button("继续编辑", () => dialog.close("stay")),
          button("放弃修改", () => dialog.close("discard"), "yd-remove"),
        ),
      );
      dialog.addEventListener(
        "close",
        () => {
          dialog.remove();
          resolve(dialog.returnValue === "discard");
        },
        { once: true },
      );
      container.append(dialog);
      dialog.showModal();
    });
  }

  // Existing IDs let the backend preserve YApi extensions when an array is
  // edited. If a legacy row has no ID and extra fields, fail rather than drop it.
  function sendRows(key, values) {
    return values.map((v, i) => {
      if (!str(v.name).trim()) throw Error(paramTitles[key] + " 第 " + (i + 1) + " 行缺少参数名称");
      const out = {};
      if (v._id != null) out._id = String(v._id);
      for (const k of Object.keys(v)) {
        if (paramKeys[key].includes(k) && v[k] != null) out[k] = str(v[k]);
        else if (k !== "_id" && !paramKeys[key].includes(k) && !out._id)
          throw Error(paramTitles[key] + " 含无法保留的扩展字段，请在原站编辑这一组参数");
      }
      return out;
    });
  }

  function payload(ctx, draft, changed, original, wiki) {
    const args = { project_id: ctx.project._id };
    if (original.revision) args.expected_revision = original.revision;
    if (wiki) return { ...args, markdown: draft.markdown };
    if (ctx.id) args.id = ctx.id;
    if (!draft.title.trim() || !draft.catid) throw Error("请填写接口名称并选择分类");
    if (!draft.path.trim().startsWith("/") || !/^[a-z][a-z0-9_-]*$/i.test(draft.method.trim()))
      throw Error("请填写 HTTP 方法和以 / 开头的接口路径");
    const keys = new Set(changed);
    if (!ctx.id)
      for (const k of ["title", "method", "path", "catid", "status", "res_body_type", "req_body_type"]) keys.add(k);
    for (const [body, type, flag] of [
      ["req_body_other", "req_body_type", "req_body_is_json_schema"],
      ["res_body", "res_body_type", "res_body_is_json_schema"],
    ]) {
      if (!keys.has(body) && !keys.has(type) && !keys.has(flag)) continue;
      if (draft[type] === "json" || draft[type] === "json-schema") {
        if (draft[body]?.trim() && (draft[flag] || draft[type] === "json-schema" || ctx.project.is_json5 === false)) {
          let value;
          try {
            value = JSON.parse(draft[body]);
          } catch {
            throw Error((body === "res_body" ? "返回数据" : "请求正文") + " 的 JSON 格式不正确");
          }
          if (
            (draft[flag] || draft[type] === "json-schema") &&
            (!value || typeof value !== "object" || Array.isArray(value))
          )
            throw Error("JSON Schema 须为对象");
        }
      }
      if (keys.has(body) && !original[type]) keys.add(type);
    }
    for (const key of keys) args[key] = paramKeys[key] ? sendRows(key, draft[key]) : draft[key];
    return args;
  }

  async function open(ctx, wiki = false) {
    const create = !ctx.id && !wiki;
    const shell = el("div", "yd");
    const bar = el("div", "yd-bar");
    const title = el("strong", "yd-name", wiki ? "项目 Wiki" : create ? "新增接口" : "接口详情");
    const error = el("div", "yd-error");
    error.hidden = true;
    error.setAttribute("role", "alert");
    const content = el("div", "yd-main");
    const back = button("← 返回", () => ctx.back());
    bar.append(back, title);
    shell.append(bar, error, content);
    ctx.root.replaceChildren(shell);
    ctx.root.scrollTop = 0;
    content.append(hint("正在读取文档…"));
    const current = () => ctx.root.contains(shell) && shell.isConnected;
    const changed = new Set();
    let saving = false,
      question = null;
    ctx.canLeave = async () => {
      if (saving) return false;
      if (!changed.size) return true;
      if (!question) question = confirmDiscard(shell);
      const discard = await question;
      question = null;
      return discard;
    };
    function report(text = "") {
      error.textContent = text;
      error.hidden = !text;
      if (text) ctx.root.scrollTop = 0;
    }
    let original = {};
    try {
      if (create && ctx.readOnly) throw Error("当前连接为只读，不能新增接口");
      if (!create)
        original = await ctx.api(wiki ? "get_project_wiki" : "get_interface", {
          project_id: ctx.project._id,
          ...(!wiki && { id: ctx.id }),
        });
      if (!current()) return;
      if (
        Number(original.project_id || ctx.project._id) !== Number(ctx.project._id) ||
        (!create && !wiki && Number(original._id) !== Number(ctx.id))
      )
        throw Error("返回的文档与当前项目或接口不符");
    } catch (err) {
      content.replaceChildren();
      if (current()) {
        report(errorText(err));
        content.append(button("重新读取", () => open(ctx, wiki)));
      }
      return;
    }
    const defaults = {
      title: "",
      catid: ctx.catid || ctx.categories?.[0]?._id || "",
      status: "undone",
      tag: [],
      path: "",
      method: "GET",
      req_params: [],
      req_headers: [],
      req_query: [],
      req_body_form: [],
      req_body_type: "form",
      req_body_other: "",
      req_body_is_json_schema: false,
      res_body_type: "json",
      res_body: "",
      res_body_is_json_schema: false,
      api_opened: false,
      custom_field_value: "",
      markdown: "",
    };
    // Sending a notification is a one-time action. Never replay a past choice.
    const initial = { ...original, switch_notice: false };
    for (const [key, v] of Object.entries(defaults)) initial[key] ??= v;
    for (const k of ["req_body_is_json_schema", "res_body_is_json_schema", "api_opened", "switch_notice"])
      initial[k] = yes(initial[k]);
    const draft = { ...initial };
    const editable = !ctx.readOnly && (create || !!original.revision);
    title.title = title.textContent = wiki ? "项目 Wiki" : create ? "新增接口" : original.title || "接口详情";
    const save = button("保存到 YApi", submit, "primary");
    const status = hint("");
    const first = (create || ctx.edit) && editable ? "edit" : "view";
    const tabs = picker(
      [
        ["view", "预览"],
        ["edit", "编辑"],
      ],
      first,
      show,
    );
    tabs.lastChild.disabled = !editable;
    const discard = button("取消修改", async () => {
      if (!(await ctx.canLeave())) return;
      changed.clear();
      if (create) return ctx.back();
      Object.assign(draft, initial);
      tabs.firstChild.click();
    });
    bar.append(tabs, spacer(), status);
    if (original.url) {
      const link = copy(original.url);
      link.textContent = "复制原文链接";
      bar.append(link);
    }
    if (editable) bar.append(discard, save);
    function sync() {
      status.textContent = !editable
        ? ctx.readOnly
          ? "只读"
          : "缺少版本标识，仅可查看"
        : saving
          ? "正在保存…"
          : changed.size
            ? "未保存"
            : "";
      discard.hidden = !create && !changed.size;
      save.hidden = !create && !changed.size && tabs.lastChild.getAttribute("aria-pressed") !== "true";
      save.disabled = saving || !changed.size;
    }
    function set(key, value) {
      draft[key] = value;
      const same = Array.isArray(value)
        ? JSON.stringify(initial[key]) === JSON.stringify(value)
        : initial[key] === value;
      if (same) changed.delete(key);
      else changed.add(key);
      sync();
    }
    function show(mode) {
      content.replaceChildren();
      ctx.root.scrollTop = 0;
      report();
      if (mode === "edit" && editable) edit(content, ctx, draft, set, wiki);
      else preview(content, ctx, draft, original, wiki);
      sync();
    }
    async function submit() {
      if (!editable || saving || !changed.size || !current()) return;
      let args;
      try {
        args = payload(ctx, draft, changed, original, wiki);
      } catch (err) {
        report(errorText(err));
        return;
      }
      saving = true;
      bar.inert = content.inert = true;
      sync();
      report();
      let result;
      try {
        result = await ctx.api(wiki ? "save_project_wiki" : create ? "create_interface" : "update_interface", args);
        if (!current()) return;
        if (!wiki && !result?.id) throw Error("保存结果缺少接口编号，请先刷新列表核对。");
      } catch (err) {
        if (current()) report(errorText(err));
        return;
      } finally {
        saving = false;
        bar.inert = content.inert = false;
        sync();
      }
      changed.clear();
      sync();
      ctx.notify?.("已保存到 YApi");
      if (wiki) {
        ctx.edit = false;
        return open(ctx, true);
      }
      ctx.saved(result.id);
    }
    shell.addEventListener("keydown", (event) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
        event.preventDefault();
        submit();
      }
    });
    show(first);
  }
  return { open: (ctx) => open(ctx), wiki: (ctx) => open(ctx, true) };
})();
