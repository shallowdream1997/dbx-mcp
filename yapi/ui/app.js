"use strict";

const host = window.dbxPlugin;
const $ = (id) => document.getElementById(id);
const form = $("draft");
const pageSize = 30;
let connection = "", group = 0, project = 0, category = 0, mode = "interfaces", page = 1;
let view = 0, treeVersion = 0, detailRequest = 0, readOnly = true;
let groups = [], expandedGroups = new Set(), cats = [], doc = null, draft = null;

function element(tag, text, className) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
}
function notice(text = "") {
  $("notice").textContent = text;
  $("notice").hidden = !text;
}
function message(error) { return error?.message || String(error); }
function rpc(name, args = {}) {
  return host.invoke("yapi/" + name, { ...args, connectionId: connection }, { timeoutMs: 90000 });
}
function selectedOptions(select, rows, first) {
  select.replaceChildren();
  if (first) select.add(new Option(first, ""));
  for (const row of rows) select.add(new Option(row.name, String(row._id)));
}
function clearDetail(title) {
  detailRequest++;
  doc = null;
  $("docTitle").textContent = title;
  $("document").replaceChildren();
  $("edit").hidden = true;
}
function clearList() {
  $("items").replaceChildren();
  $("pager").hidden = true;
}
function displayTab() {
  const wiki = mode === "wiki";
  $("wikiTab").setAttribute("aria-pressed", String(wiki));
  $("interfacesTab").setAttribute("aria-pressed", String(!wiki));
  $("sidebar").hidden = wiki;
  document.querySelector("main").classList.toggle("wiki", wiki);
}

function treeButton(label, selected, action) {
  const button = element("button", label, "tree-button");
  button.type = "button";
  button.setAttribute("aria-current", String(selected));
  button.onclick = action;
  return button;
}
function renderTree() {
  const root = $("groups"), query = $("projectSearch").value.trim().toLowerCase();
  root.replaceChildren();
  for (const entry of groups) {
    const groupMatches = entry.name.toLowerCase().includes(query);
    const projects = (entry.projects || []).filter((row) => groupMatches || row.name.toLowerCase().includes(query));
    if (query && !groupMatches && !projects.length && entry.projects) continue;

    const branch = element("details");
    branch.open = Boolean(query) || expandedGroups.has(entry._id);
    branch.ontoggle = () => {
      if (query) return;
      if (branch.open) expandedGroups.add(entry._id);
      else expandedGroups.delete(entry._id);
    };
    const summary = element("summary", entry.name || "分组 " + entry._id);
    const count = entry.projects ? String(entry.projects.length) : entry.error ? "!" : "…";
    summary.append(element("span", count, "group-count"));
    branch.append(summary);
    const children = element("div", undefined, "group-projects");
    if (entry.error) {
      children.append(element("p", entry.error, "muted group-message"));
      children.append(treeButton("重新加载", false, () => loadGroup(entry, treeVersion)));
    } else if (!entry.projects) {
      children.append(element("p", "正在读取项目…", "muted group-message"));
    } else if (!projects.length) {
      children.append(element("p", query ? "没有匹配的项目" : "暂无可见项目", "muted group-message"));
    }
    for (const row of projects) {
      const selected = group === entry._id && project === row._id;
      children.append(treeButton(row.name, selected, () => openProject(entry._id, row._id)));
      if (selected) {
        const categories = element("div", undefined, "category-tree");
        categories.append(treeButton("全部接口", mode === "interfaces" && category === 0, () => selectCategory(0)));
        for (const item of cats) {
          categories.append(treeButton(item.name, mode === "interfaces" && category === item._id, () => selectCategory(item._id)));
        }
        children.append(categories);
      }
    }
    branch.append(children);
    root.append(branch);
  }
  if (query && !root.children.length) root.append(element("p", "没有匹配的分组或项目", "muted"));
}

async function loadGroup(entry, token) {
  entry.error = null;
  entry.projects = null;
  renderTree();
  try {
    const data = await rpc("list_projects", { group_id: entry._id });
    if (token === treeVersion) entry.projects = data.projects;
  } catch (err) {
    if (token === treeVersion) entry.error = message(err);
  }
  if (token === treeVersion) renderTree();
}
async function loadGroups() {
  const token = ++treeVersion;
  const oldGroup = group, oldProject = project;
  ++view;
  group = project = category = 0;
  groups = [];
  cats = [];
  clearList();
  clearDetail("正在读取分组…");
  $("currentProject").textContent = "请选择项目";
  $("create").disabled = true;
  $("groupCount").textContent = "";
  $("groups").replaceChildren();
  notice();
  try {
    const result = await rpc("list_groups");
    if (token !== treeVersion) return;
    readOnly = result.read_only;
    groups = result.groups.map((entry) => ({ ...entry, projects: null, error: null }));
    expandedGroups = new Set(groups.map((entry) => entry._id));
    $("groupCount").textContent = groups.length + " 个分组";
    renderTree();
    await Promise.all(groups.map((entry) => loadGroup(entry, token)));
    if (token !== treeVersion || project) return;
    const previous = groups.find((entry) => entry._id === oldGroup && entry.projects?.some((row) => row._id === oldProject));
    const preferred = groups.find((entry) => entry._id === result.default_group && entry.projects?.length);
    const first = previous || preferred || groups.find((entry) => entry.projects?.length);
    if (first) {
      const row = previous ? first.projects.find((item) => item._id === oldProject) : first.projects[0];
      await openProject(first._id, row._id);
    } else {
      clearDetail("没有可见的项目");
    }
  } catch (err) {
    if (token === treeVersion) { clearDetail("无法读取分组"); notice(message(err)); }
  }
}
async function openProject(groupID, projectID) {
  const token = ++view;
  group = groupID;
  project = projectID;
  category = 0;
  cats = [];
  page = 1;
  $("keyword").value = "";
  const entry = groups.find((item) => item._id === groupID);
  const row = entry?.projects?.find((item) => item._id === projectID);
  $("currentProject").textContent = row?.name || "项目 " + projectID;
  clearList();
  clearDetail("正在读取文档…");
  $("create").disabled = true;
  renderTree();
  displayTab();
  notice();
  try {
    const data = await rpc("list_categories", { project_id: project });
    if (token !== view) return;
    cats = data.categories;
    $("create").disabled = readOnly || !cats.length;
    renderTree();
    if (mode === "wiki") await loadWiki();
    else await loadList();
  } catch (err) {
    if (token === view) { clearDetail("无法读取文档"); notice(message(err)); }
  }
}
function selectCategory(id) {
  category = id;
  page = 1;
  mode = "interfaces";
  displayTab();
  renderTree();
  notice();
  loadList();
}
async function loadWiki() {
  if (!project) return;
  const token = ++view;
  clearDetail("正在读取 Wiki…");
  try {
    const wiki = await rpc("get_project_wiki", { project_id: project });
    if (token === view) showDocument(wiki);
  } catch (err) {
    if (token === view) { clearDetail("无法读取 Wiki"); notice(message(err)); }
  }
}
async function loadList(preferredID) {
  if (!project || mode !== "interfaces") return;
  const token = ++view;
  clearList();
  clearDetail("正在读取接口…");
  const args = { project_id: project, keyword: $("keyword").value.trim(), page, limit: pageSize };
  if (category) args.catid = category;
  try {
    const result = await rpc("list_interfaces", args);
    if (token !== view) return;
    let previousCategory = 0;
    for (const item of result.list) {
      if (item.catid !== previousCategory) {
        previousCategory = item.catid;
        const name = cats.find((cat) => cat._id === item.catid)?.name || "接口分类";
        $("items").append(element("div", name, "item-category"));
      }
      const button = element("button", undefined, "item");
      button.dataset.id = item._id;
      button.append(element("strong", item.title), element("small", item.method + " " + item.path));
      button.onclick = () => openInterface(item._id);
      $("items").append(button);
    }
    if (!result.list.length) $("items").append(element("p", "没有匹配的接口", "muted"));
    const pages = Math.max(1, Math.ceil(result.count / pageSize));
    $("pageInfo").textContent = "共 " + result.count + " 个接口 · " + page + " / " + pages;
    $("prev").disabled = page <= 1;
    $("next").disabled = page >= pages;
    $("pager").hidden = false;
    const id = preferredID || result.list[0]?._id;
    if (id) await openInterface(id);
    else clearDetail("暂无接口文档");
  } catch (err) {
    if (view === token) { clearDetail("无法读取接口目录"); notice(message(err)); }
  }
}
async function openInterface(id) {
  clearDetail("正在读取接口…");
  for (const row of $("items").querySelectorAll(".item")) row.setAttribute("aria-current", String(Number(row.dataset.id) === id));
  const token = detailRequest;
  try {
    const data = await rpc("get_interface", { project_id: project, id });
    if (token === detailRequest) showDocument(data);
  } catch (err) {
    if (token === detailRequest) { clearDetail("无法读取接口"); notice(message(err)); }
  }
}

const proseTags = new Set("p br h1 h2 h3 h4 h5 h6 strong b em i s del u ul ol li pre code blockquote table thead tbody tr th td hr".split(" "));
const skippedTags = new Set(["script", "style", "template", "iframe", "object", "svg", "math"]);
function richText(html) {
  const template = document.createElement("template");
  template.innerHTML = html;
  const root = element("div", undefined, "prose");
  function copy(source, parent) {
    for (const node of source.childNodes) {
      if (node.nodeType === Node.TEXT_NODE) { parent.append(node.textContent); continue; }
      if (node.nodeType !== Node.ELEMENT_NODE || skippedTags.has(node.localName)) continue;
      if (node.localName === "img") {
        parent.append(element("span", node.getAttribute("alt") || node.getAttribute("src") || "图片"));
        continue;
      }
      const child = proseTags.has(node.localName) ? element(node.localName) : document.createDocumentFragment();
      copy(node, child);
      if (node.localName === "a" && node.getAttribute("href")) child.append(" (" + node.getAttribute("href") + ")");
      parent.append(child);
    }
  }
  copy(template.content, root);
  return root;
}
function showBody(container, title, value) {
  if (!value) return;
  let formatted = value;
  try { formatted = JSON.stringify(JSON.parse(value), null, 2); } catch { /* YApi also accepts text and XML. */ }
  container.append(element("h3", title), element("pre", formatted));
}
function parameterTable(container, title, rows) {
  if (!rows?.length) return;
  const cols = [["name", "名称"], ["required", "必填"], ["type", "类型"], ["value", "值"], ["example", "示例"], ["desc", "说明"]]
    .filter(([key]) => rows.some((r) => r[key] !== undefined && r[key] !== ""));
  const table = element("table"), heading = table.createTHead().insertRow();
  for (const [, label] of cols) heading.append(element("th", label));
  const body = table.createTBody();
  for (const r of rows) {
    const row = body.insertRow();
    for (const [key] of cols) {
      const value = key === "required" && r[key] != null ? (String(r[key]) === "1" ? "是" : "否") : r[key];
      row.append(element("td", value ?? ""));
    }
  }
  container.append(element("h3", title), table);
}
function showDocument(data) {
  doc = data;
  const wiki = mode === "wiki", body = $("document");
  body.replaceChildren();
  $("docTitle").textContent = wiki ? "项目 Wiki" : data.title;
  $("edit").hidden = readOnly;
  $("edit").textContent = wiki && !data.exists ? "编写 Wiki" : "编辑";
  if (!wiki) {
    body.append(element("pre", data.method + "  " + data.path, "route"));
    const category = cats.find((c) => c._id === data.catid)?.name;
    const status = data.status === "done" ? "已完成" : "未完成";
    body.append(element("p", [category, status, ...(data.tag || [])].filter(Boolean).join(" · "), "meta"));
  }
  if (data.desc) body.append(richText(data.desc));
  else if (data.markdown) body.append(element("pre", data.markdown));
  else if (wiki) body.append(element("p", "此项目尚无 Wiki 正文。", "muted"));
  if (!wiki) {
    parameterTable(body, "路径参数", data.req_params);
    parameterTable(body, "查询参数", data.req_query);
    parameterTable(body, "请求头", data.req_headers);
    parameterTable(body, "表单参数", data.req_body_form);
    showBody(body, "请求体 · " + (data.req_body_is_json_schema ? "JSON Schema" : data.req_body_type || "示例"), data.req_body_other);
    showBody(body, "响应 · " + (data.res_body_is_json_schema ? "JSON Schema" : data.res_body_type || "示例"), data.res_body);
    if (data.custom_field_value) body.append(element("h3", "自定义字段"), element("p", data.custom_field_value));
  }
  body.append(element("p", data.url, "source"));
}

const arrayInputs = {
  req_params: ["paramFields", "路径参数", '[{"name":"id","desc":"订单编号"}]'],
  req_query: ["paramFields", "查询参数", '[{"name":"page","required":"0","example":"1"}]'],
  req_headers: ["paramFields", "请求头", '[{"name":"Accept","value":"application/json"}]'],
  req_body_form: ["formField", "表单参数", '[{"name":"file","type":"file","required":"1"}]'],
  tag: ["tagsField", "接口标签", '["订单"]'],
};
for (const [key, [parent, label, hint]] of Object.entries(arrayInputs)) {
  const node = element("label", label + " · JSON 数组");
  const input = element("textarea", undefined, "code");
  input.name = key;
  input.rows = key === "tag" ? 2 : 4;
  input.spellcheck = false;
  input.placeholder = hint;
  node.append(input);
  $(parent).append(node);
}
function inputValue(input) {
  if (input.type === "checkbox") return input.checked;
  if (input.name === "catid") return Number(input.value);
  return input.value;
}
function openEditor(create) {
  if (!project || readOnly || (!create && !doc)) return;
  const wiki = mode === "wiki";
  const data = create ? {} : doc;
  draft = { create, wiki, id: data._id, project, revision: data.revision, initial: {} };
  $("editTitle").textContent = wiki ? "编写项目 Wiki" : create ? "新增接口文档" : "编辑接口文档";
  $("identity").hidden = $("protocol").hidden = wiki;
  for (const d of form.querySelectorAll("details")) d.open = false;
  $("saveStatus").textContent = "";
  $("legacy").hidden = !data.desc || Boolean(data.markdown);
  selectedOptions(form.elements.catid, cats);
  const defaults = {
    title: "", path: "", method: "GET", catid: category || cats[0]?._id,
    status: "undone", res_body_type: "json", markdown: data.desc ? richText(data.desc).textContent : "",
  };
  for (const input of form.querySelectorAll("[name]")) {
    const key = input.name;
    input.disabled = wiki && key !== "markdown";
    if (input.disabled) continue;
    const value = data[key] ?? defaults[key] ?? "";
    if (input.type === "checkbox") input.checked = value === true || value === "true";
    else if (key in arrayInputs) input.value = data[key]?.length ? JSON.stringify(data[key], null, 2) : "";
    else if (key === "markdown") input.value = data.markdown || defaults.markdown;
    else input.value = value;
    draft.initial[key] = inputValue(input);
  }
  $("fields").disabled = $("cancel").disabled = $("save").disabled = false;
  $("editor").showModal();
}
function gather(d) {
  const args = { project_id: d.project };
  if (!d.create && !d.wiki) args.id = d.id;
  if (d.revision) args.expected_revision = d.revision;
  let changes = 0;
  for (const key of Object.keys(d.initial)) {
    const input = form.elements.namedItem(key);
    let value = inputValue(input);
    const required = d.create && ["catid", "title", "method", "path"].includes(key);
    if (!required && value === d.initial[key]) continue;
    if (key in arrayInputs) {
      try { value = JSON.parse(value.trim() || "[]"); } catch { throw Error(arrayInputs[key][1] + "需要有效的 JSON 数组"); }
      if (!Array.isArray(value)) throw Error(arrayInputs[key][1] + "需要 JSON 数组");
    }
    args[key] = value;
    changes++;
  }
  if (!changes) throw Error("没有需要保存的修改");
  return args;
}
async function saveDocument() {
  const d = draft;
  if (!d || $("save").disabled || !form.reportValidity()) return;
  try {
    const args = gather(d);
    $("fields").disabled = $("cancel").disabled = $("save").disabled = true;
    $("saveStatus").textContent = "正在保存…";
    const name = d.wiki ? "save_project_wiki" : d.create ? "create_interface" : "update_interface";
    const result = await rpc(name, args);
    if (d !== draft) return;
    $("editor").close();
    notice("已保存到 YApi");
    if (d.wiki) {
      const token = ++view;
      try {
        const wiki = await rpc("get_project_wiki", { project_id: d.project });
        if (view === token) showDocument(wiki);
      } catch (err) {
        if (view === token) { clearDetail("Wiki 已保存"); notice("已保存，重新读取失败。" + message(err)); }
      }
    } else {
      if (d.create) {
        category = args.catid;
        page = 1;
        $("keyword").value = "";
        renderTree();
      }
      await loadList(result.id);
    }
  } catch (err) {
    if (d === draft) $("saveStatus").textContent = message(err);
  } finally {
    if (d === draft) $("fields").disabled = $("cancel").disabled = $("save").disabled = false;
  }
}

$("save").onclick = saveDocument;
$("editor").addEventListener("close", () => { draft = null; });
$("editor").addEventListener("cancel", (event) => { if ($("save").disabled) event.preventDefault(); });
$("cancel").onclick = () => $("editor").close();
$("create").onclick = () => openEditor(true);
$("edit").onclick = () => openEditor(false);
$("refresh").onclick = loadGroups;
$("projectSearch").oninput = renderTree;
for (const tab of ["interfaces", "wiki"]) {
  $(tab + "Tab").onclick = () => {
    if (mode === tab) return;
    mode = tab;
    displayTab();
    renderTree();
    notice();
    if (tab === "wiki") loadWiki();
    else loadList();
  };
}
$("searchButton").onclick = () => { page = 1; notice(); loadList(); };
$("keyword").onkeydown = (event) => {
  if (event.key === "Enter" && !event.isComposing) { event.preventDefault(); $("searchButton").click(); }
};
$("prev").onclick = () => { page--; loadList(); };
$("next").onclick = () => { page++; loadList(); };

async function bind(ctx) {
  const next = ctx?.connectionId || ctx?.connection?.id || ctx?.id || "";
  if (next && next === connection) return;
  ++view;
  ++treeVersion;
  draft = null;
  if ($("editor").open) $("editor").close();
  connection = next;
  group = project = category = 0;
  groups = [];
  cats = [];
  mode = "interfaces";
  readOnly = true;
  $("projectSearch").value = "";
  $("keyword").value = "";
  $("connection").textContent = ctx?.connection?.name || ctx?.name || "";
  $("refresh").disabled = !next;
  displayTab();
  if (next) await loadGroups();
  else {
    $("groups").replaceChildren();
    $("groupCount").textContent = "";
    $("currentProject").textContent = "请选择项目";
    $("create").disabled = true;
    clearList();
    clearDetail("请从 DBX 的 YApi 连接打开工作台");
  }
}
(async () => {
  if (!host) throw Error("请在 DBX 中打开 YApi 工作台");
  await host.ready;
  host.onContext?.((ctx) => bind(ctx).catch((err) => notice(message(err))));
  await bind(host.context);
})().catch((err) => notice(message(err)));
