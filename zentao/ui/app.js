const host = window.dbxPlugin;

const BUG_TABS = [
  ["unclosed", "未关闭"],
  ["all", "所有"],
  ["assigntome", "指派给我"],
  ["openedbyme", "由我创建"],
  ["resolvedbyme", "由我解决"],
  ["unconfirmed", "未确认"],
  ["unresolved", "未解决"],
  ["toclosed", "待关闭"],
];

const STORY_TABS = [
  ["unclosed", "未关闭"],
  ["allstory", "所有需求"],
  ["draftstory", "草稿"],
  ["activestory", "激活"],
  ["changedstory", "已变更"],
  ["willclose", "待关闭"],
  ["closedstory", "已关闭"],
  ["assignedtome", "指给我"],
  ["openedbyme", "我创建"],
];

const STORY_STATUS = {
  draft: "草稿", active: "激活", changed: "已变更", reviewing: "评审中",
  willclose: "待关闭", closed: "已关闭",
};

const STORY_STAGE = {
  wait: "未开始", planned: "已计划", projected: "已立项", developing: "开发中",
  testing: "测试中", verified: "已验收", released: "已发布", closed: "已关闭",
};

const BUG_STATUS = { active: "激活", resolved: "已解决", closed: "已关闭" };
const TASK_STATUS = { wait: "未开始", doing: "进行中", blocked: "已阻塞", done: "完成" };
const SEVERITY = ["S0", "S1", "S2", "S3", "S4"];

const ERROR_TEXT = {
  auth_required: "禅道会话已失效，请在连接设置中更新凭据后重新连接。",
  forbidden: "当前账号无权访问该数据。",
  not_found: "数据不存在或已被删除。",
  invalid_config: "连接配置有误，请检查地址与上下文路径。",
  invalid_params: "请求参数不合法。",
  timeout: "禅道响应超时，请稍后重试。",
  upstream_error: "禅道返回了无法解析的结果。",
};

const seq = { bugs: 0, tasks: 0, drawer: 0, stories: 0, builds: 0 };

const state = {
  connectionId: "",
  baseUrl: "",
  user: null,
  products: [],
  productId: 0,
  modules: [],
  users: {},
  readOnly: true,
  bugOptions: null,
  testOptions: null,
  search: { active: false, keyword: "", page: 1, total: 0, pageTotal: 0 },
  story: { browseType: "unclosed", moduleId: 0, scope: "product", projectId: 0, page: 1, pageSize: 20, total: 0, pageTotal: 1 },
  storyModules: [],
  projects: [],
  buildProjectId: 0,
  taskUsers: {},
  view: "bugs",
  bug: { browseType: "unclosed", moduleId: 0, page: 1, pageSize: 20, total: 0, pageTotal: 1 },
  task: {
    scope: "local",
    status: "wait",
    page: 1,
    pageSize: 20,
    total: 0,
    pageTotal: 1,
  },
};

const $ = (id) => document.getElementById(id);

function connectionIdOf(context) {
  if (!context || typeof context !== "object") return "";
  if (typeof context.connectionId === "string" && context.connectionId) return context.connectionId;
  const connection = context.connection;
  if (connection && typeof connection === "object" && typeof connection.id === "string") {
    return connection.id;
  }
  return "";
}

function normalizeError(error) {
  if (error && typeof error.kind === "string" && typeof error.detail === "string") return error;
  const message = String((error && error.message) || error || "未知错误");
  const match = message.match(/^([a-z_]+):\s*([\s\S]*)$/);
  return {
    kind: match ? match[1] : "request_failed",
    detail: (match ? match[2] : message).trim(),
  };
}

async function rpc(method, params) {
  if (!state.connectionId) {
    throw { kind: "auth_required", detail: "缺少连接，请从禅道连接打开工作台" };
  }
  try {
    const result = await host.invoke(
      method,
      Object.assign({ connectionId: state.connectionId }, params || {}),
      { timeoutMs: 120000 },
    );
    if (result?.verified === false) {
      const detail = typeof result.message === "string" ? result.message : "";
      throw { kind: "unverified", detail: (detail ? detail + "。" : "") + "提交结果尚未核实，请先在禅道核对再重试。" };
    }
    if (result?.ok === false || result?.success === false) {
      throw { kind: "request_failed", detail: result.message || "禅道未接受该请求" };
    }
    return result;
  } catch (error) {
    throw normalizeError(error);
  }
}

function showBanner(error, tone) {
  const banner = $("banner");
  const text = $("banner-text");
  banner.hidden = false;
  banner.className = "banner" + (tone === "info" ? " info" : "");
  const message =
    typeof error === "string"
      ? error
      : ERROR_TEXT[error.kind] && !error.detail
        ? ERROR_TEXT[error.kind]
        : (ERROR_TEXT[error.kind] || "请求失败") + (error.detail ? `（${error.detail}）` : "");
  text.textContent = message;
}

function reportError(error) {
  const parsed = normalizeError(error);
  if (parsed.kind === "auth_required") {
    surfaceAuthError(parsed);
    return;
  }
  showBanner(parsed);
}

function hideBanner() {
  $("banner").hidden = true;
  $("banner-action").hidden = true;
  stopSessionWatch();
}

// ---- 会话续期：cookie 模式没法自动重登，但可以一键打开宿主的连接设置 ----
let sessionWatch = null;

function stopSessionWatch() {
  if (sessionWatch) {
    clearInterval(sessionWatch);
    sessionWatch = null;
  }
}

// 用户粘完新 Cookie 保存后，宿主不会通知插件，所以轮询探测直到恢复。
function watchSessionRecovery() {
  stopSessionWatch();
  let attempts = 0;
  sessionWatch = setInterval(async () => {
    attempts += 1;
    if (attempts > 40) {
      stopSessionWatch();
      return;
    }
    try {
      const me = await rpc("zentao/me");
      state.user = me.user || me;
      stopSessionWatch();
      hideBanner();
      showToast("会话已恢复");
      boot();
    } catch (error) {
      /* 还没好，继续等 */
    }
  }, 3000);
}

async function openConnectionEditor() {
  const connections = host && host.connections;
  if (!connections || typeof connections.openEdit !== "function") {
    showToast("当前宿主不支持打开连接设置，请手动到连接里更新会话 Cookie");
    return;
  }
  try {
    await connections.openEdit({ connectionId: state.connectionId });
    showToast("更新 Cookie 并保存后，这里会自动恢复");
    watchSessionRecovery();
  } catch (error) {
    showToast("打开连接设置失败：" + ((error && error.message) || error));
  }
}

// 所有 auth_required 的出口都汇到这里：横幅 + 一键续期按钮。
function surfaceAuthError(error) {
  showBanner(error);
  const action = $("banner-action");
  const editable = host && host.capabilities && host.capabilities.connectionEditApi;
  action.hidden = !(editable && host.connections && typeof host.connections.openEdit === "function");
  action.onclick = openConnectionEditor;
}

function applyTheme() {
  const appearance = (host && host.theme && host.theme.appearance) || "light";
  document.documentElement.dataset.theme = appearance === "light" ? "light" : "dark";
}

async function storageGet(key) {
  try {
    if (!host.storage || typeof host.storage.get !== "function") return null;
    return await host.storage.get(key);
  } catch (error) {
    return null;
  }
}

async function storageSet(key, value) {
  try {
    if (host.storage && typeof host.storage.set === "function") {
      await host.storage.set(key, value);
    }
  } catch (error) {
    /* storage is best effort */
  }
}

function displayName(account, users) {
  if (!account) return "-";
  const name = users && users[account];
  return name || account;
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = String(text);
  return node;
}

const ALLOWED_TAGS = new Set([
  "P", "BR", "STRONG", "B", "EM", "I", "U", "S", "UL", "OL", "LI", "DIV", "SPAN",
  "PRE", "CODE", "BLOCKQUOTE", "H1", "H2", "H3", "H4", "H5", "H6",
  "TABLE", "THEAD", "TBODY", "TR", "TD", "TH", "HR", "A", "IMG",
]);
const DROP_WITH_CHILDREN = new Set([
  "SCRIPT", "STYLE", "META", "LINK", "IFRAME", "OBJECT", "EMBED", "FORM",
  "INPUT", "BUTTON", "SELECT", "TEXTAREA", "SVG", "MATH", "BASE", "TITLE", "HEAD",
]);
// 链接与图片地址：绝对地址、锚点、站内相对路径都放行；`//host` 这种协议相对写法挡掉。
const SAFE_HREF = /^(?:https?:\/\/|mailto:|#|\/(?!\/)|\.{1,2}\/)/i;
const SAFE_IMAGE = /^(?:https?:\/\/|data:image\/(?:png|jpe?g|gif|webp);base64,|\/(?!\/)|\.{1,2}\/)/i;
// 行内样式里可能出现的老式执行面。
const UNSAFE_STYLE = /(?:expression\s*\(|url\s*\(\s*['"]?\s*javascript:|behavior\s*:|-moz-binding)/i;
// 每种标签保留哪些属性；`true` 表示原样保留，正则表示取值必须匹配。其余属性一律丢弃。
const ALLOWED_ATTRS = {
  A: { href: SAFE_HREF },
  IMG: { src: SAFE_IMAGE, alt: true },
  TD: { colspan: true, rowspan: true },
  TH: { colspan: true, rowspan: true },
  OL: { start: true },
};

// class 无害且禅道用它挂语义标记（tag-hard / tag-new），编辑往返必须留着。
// style 分档：编辑/保存保留（否则存一次就把排版削平），展示时丢弃——
// position:fixed 之类会顶穿插件自己的布局。
function allowedAttr(tagName, attr, keepStyle) {
  const name = attr.name.toLowerCase();
  if (name === "class") return attr.value;
  if (name === "style") {
    if (!keepStyle) return "";
    return UNSAFE_STYLE.test(attr.value) ? "" : attr.value;
  }
  const rules = ALLOWED_ATTRS[tagName];
  if (!rules || !Object.prototype.hasOwnProperty.call(rules, name)) return "";
  const rule = rules[name];
  if (rule === true) return attr.value;
  return rule.test(String(attr.value || "").trim()) ? attr.value : "";
}

// Allowlist sanitizer: keeps text and a small set of structural tags, keeps only
// the attributes above (with javascript:/data:text/html rejected), and unwraps
// unknown tags. options.style 决定行内样式是否保留。
function sanitizeHtml(html, options) {
  const keepStyle = !!(options && options.style);
  if (!html) return "";
  let source = null;
  try {
    const parsed = new DOMParser().parseFromString(`<div>${html}</div>`, "text/html");
    source = parsed.body.firstElementChild || parsed.body;
  } catch (error) {
    source = null;
  }
  if (!source || !source.childNodes || !source.childNodes.length) {
    // Fallback for environments where DOMParser returns an empty body.
    source = document.createElement("div");
    source.innerHTML = html;
  }
  const output = document.createElement("div");

  const copy = (from, to) => {
    for (const node of Array.from(from.childNodes)) {
      if (node.nodeType === Node.TEXT_NODE) {
        to.appendChild(document.createTextNode(node.nodeValue));
        continue;
      }
      if (node.nodeType !== Node.ELEMENT_NODE) continue;
      if (DROP_WITH_CHILDREN.has(node.tagName)) continue;
      if (!ALLOWED_TAGS.has(node.tagName)) {
        copy(node, to);
        continue;
      }
      const clone = document.createElement(node.tagName.toLowerCase());
      for (const attr of Array.from(node.attributes)) {
        const value = allowedAttr(node.tagName, attr, keepStyle);
        if (value) clone.setAttribute(attr.name.toLowerCase(), value);
      }
      if (node.tagName === "A" && clone.getAttribute("href")) {
        clone.setAttribute("rel", "noreferrer noopener");
      }
      copy(node, clone);
      to.appendChild(clone);
    }
  };

  copy(source, output);
  return output.innerHTML;
}

// 浏览器在 contenteditable 里按回车生成 <div>，禅道用 <p>；统一成段落，
// 免得富文本编辑几次后步骤里混进一堆 div。
function normalizeRich(html) {
  const holder = document.createElement("div");
  // 编辑/保存路径按"保真"清洗：留下 class 与 style，禅道里存的排版不会被削。
  holder.innerHTML = sanitizeHtml(html, { style: true });
  for (const div of Array.from(holder.querySelectorAll("div"))) {
    if (div.querySelector("div, p, ul, ol, table, pre, blockquote, h1, h2, h3, h4, h5, h6")) continue;
    const paragraph = document.createElement("p");
    // div 换成 p 时属性要跟着走，否则 class/style 会随着这次规范化丢掉。
    for (const attr of Array.from(div.attributes)) paragraph.setAttribute(attr.name, attr.value);
    while (div.firstChild) paragraph.appendChild(div.firstChild);
    if (!paragraph.firstChild) paragraph.appendChild(document.createElement("br"));
    div.replaceWith(paragraph);
  }
  return holder.innerHTML;
}

// 纯文本粘贴（或 AI 调用方只给了文本）转成段落，否则换行在禅道里会丢。
function textToHtml(text) {
  const escaped = String(text || "")
    .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const blocks = escaped.split(/\n{2,}/).map((block) => block.trim()).filter(Boolean);
  if (!blocks.length) return "";
  return blocks.map((block) => `<p>${block.replace(/\n/g, "<br>")}</p>`).join("");
}


async function boot() {
  hideBanner();
  try {
    const me = await rpc("zentao/me");
    state.user = me.user || me;
    state.readOnly = me.readOnly === true;
    state.baseUrl = typeof me.baseUrl === "string" ? me.baseUrl : "";
    $("bug-create").hidden = state.readOnly;
    for (const id of ["task-create", "build-create", "story-create"]) $(id).hidden = state.readOnly;
    updateBulkBugVisibility();
    $("user").textContent = state.user
      ? `${state.user.realname || state.user.account}（${state.user.account}）`
      : "";
  } catch (error) {
    showBanner(error);
  }

  try {
    const stored = await storageGet("zentao.product");
    await loadProducts(stored ? Number(stored) : 0);
  } catch (error) {
    showBanner(error);
  }
}

async function loadProducts(preferredId) {
  const result = await rpc("zentao/products", { status: "noclosed", page: 1, pageSize: 100 });
  state.products = result.items || [];
  const select = $("product");
  select.textContent = "";
  for (const product of state.products) {
    const option = el("option", null, `${product.name} (#${product.id})`);
    option.value = String(product.id);
    select.appendChild(option);
  }
  if (!state.products.length) {
    select.appendChild(el("option", null, "没有可访问的产品"));
    renderBugs();
    return;
  }
  let preferred = preferredId;
  if (!state.products.some((product) => product.id === preferred)) {
    try {
      const defaults = await rpc("zentao/default-product");
      preferred = defaults.productId || 0;
    } catch (error) {
      preferred = 0;
    }
  }
  const exists = state.products.some((product) => product.id === preferred);
  state.productId = exists ? preferred : state.products[0].id;
  select.value = String(state.productId);
  await Promise.all([loadModules(), loadBugs(), loadTasks()]);
}

async function loadModules() {
  try {
    state.modules = (await rpc("zentao/modules", { productId: state.productId })) || [];
  } catch (error) {
    state.modules = [];
  }
  if (!state.moduleCombo) return;
  const options = [{ value: "0", label: "全部模块" }];
  for (const module of state.modules) {
    const depth = (module.path || "").split("/").filter(Boolean).length - 1;
    options.push({ value: String(module.id), label: `${"　".repeat(Math.max(0, depth))}${module.name}` });
  }
  state.moduleCombo._setOptions(options, String(state.bug.moduleId || 0));
}

function updateBulkBugVisibility() {
  $("bug-confirm-mine").hidden = state.readOnly;
  $("bug-resolve-mine").hidden = state.readOnly;
}

function renderBugTabs() {
  updateBulkBugVisibility();
  const tabs = $("bug-tabs");
  tabs.textContent = "";
  for (const [value, label] of BUG_TABS) {
    const button = el("button", value === state.bug.browseType ? "active" : "", label);
    button.type = "button";
    button.addEventListener("click", () => {
      if (state.bug.browseType === value) return;
      if (state.search.active) clearSearch();
      state.bug.browseType = value;
      state.bug.moduleId = 0;
      state.bug.page = 1;
      state.bug.total = 0;
      if (state.moduleCombo) state.moduleCombo._setValue("0");
      renderBugTabs();
      loadBugs();
    });
    tabs.appendChild(button);
  }
}

async function bulkMyBugs(action) {
  const resolving = action === "resolve";
  const label = resolving ? "解决" : "确认";
  const button = $(`bug-${action}-mine`);
  if (button.disabled || state.readOnly) return;
  const { connectionId, productId } = state;
  const account = state.user && state.user.account;
  if (!connectionId || !productId || !account) { showBanner("无法确定当前连接、产品或账号"); return; }
  const sameScope = () => state.connectionId === connectionId && state.productId === productId &&
    state.user?.account === account && state.view === "bugs" && !state.readOnly;
  const checkScope = () => { if (!sameScope()) throw new Error("产品、连接或账号已更改，批量操作已停止"); };
  const eligible = bug => bug.assignedTo === account && bug.status === "active" &&
    (bug.productId == null || bug.productId === productId) && (resolving || bug.confirmed === false);
  const resetButton = () => {
    button.disabled = false;
    button.textContent = `一键${label}我的 Bug`;
    updateBulkBugVisibility();
  };
  async function apply(bugs, values, types) {
    let completed = 0, skipped = 0, currentId = 0, failure = "";
    button.disabled = true;
    try {
      for (const bug of bugs) {
        checkScope();
        currentId = bug.id;
        button.textContent = `正在${label} #${currentId}…`;
        const detail = await rpc("zentao/bug", { bugId: currentId });
        checkScope();
        const current = detail && detail.bug;
        if (!current || current.id !== currentId) throw new Error("无法核实 Bug 当前状态");
        if (!eligible(current)) { skipped++; continue; }
        const params = { bugId: currentId, expectedAssignedTo: account, expectedProductId: productId, comment: "" };
        if (resolving) {
          const type = types.find(item => item.value === current.type)?.label || current.type || "";
          Object.assign(params, { resolution: "fixed", resolvedBuild: values.resolvedBuild,
            comment: values.comment.replaceAll("{类型}", () => type) });
        }
        await rpc(`zentao/bug/${action}`, params);
        completed++;
        currentId = 0;
      }
    } catch (error) {
      const parsed = normalizeError(error);
      failure = `批量${label}已停止：已成功 ${completed} 条${currentId ? `；请核对 Bug #${currentId}` : ""}。${ERROR_TEXT[parsed.kind] || ""} ${parsed.detail || ""}`;
    } finally { resetButton(); }
    if (sameScope()) {
      if (state.search.active) await runSearch(state.search.page);
      else await loadBugs();
    }
    if (failure) showBanner(failure);
    else showToast(`批量${label}完成：${completed} 条${skipped ? `，已跳过 ${skipped} 条` : ""}`);
  }
  button.disabled = true;
  button.textContent = "正在读取全部 Bug…";
  try {
    const bugs = new Map();
    let page = 1, pages = 1, total = 0;
    do {
      checkScope();
      const result = await rpc("zentao/bugs", { productId, browseType: "assigntome", moduleId: 0, page, pageSize: 100, recTotal: total });
      checkScope();
      if (!result || !Array.isArray(result.items) || !Number.isInteger(result.pageTotal) || result.pageTotal < 0 || !Number.isInteger(result.total) || result.total < 0) throw new Error("Bug 列表分页结果不完整，未继续操作");
      if (page > 1 && (result.total !== total || Math.max(1, result.pageTotal) !== pages)) throw new Error("Bug 列表分页发生变化，未继续操作");
      pages = Math.max(1, result.pageTotal);
      total = result.total;
      if (page > 1 && result.items.length === 0) throw new Error("Bug 列表分页结果不完整，未继续操作");
      for (const bug of result.items) {
        if (!Number.isInteger(bug.id) || bug.id <= 0 || bugs.has(bug.id)) throw new Error("Bug 列表发生变化或包含重复记录，未继续操作");
        bugs.set(bug.id, bug);
      }
      page++;
    } while (page <= pages);
    if (bugs.size !== total) throw new Error("Bug 列表数量发生变化，未继续操作");
    const selected = Array.from(bugs.values()).filter(eligible);
    if (!selected.length) { showToast(`当前产品没有指派给我且待${label}的 Bug`); return; }
    if (!resolving) { await apply(selected); return; }
    const [builds, types, note] = await Promise.all([
      rpc("zentao/builds", { productId }).catch(() => []),
      ensureBugOptions().then(options => options.types || []).catch(() => []),
      storageGet(`resolve-note:${connectionId}:${account}`),
    ]);
    checkScope();
    openModal({
      title: `解决当前产品指派给我的 ${selected.length} 条激活 Bug`,
      submitLabel: `解决 ${selected.length} 条 Bug`,
      fields: [
        { key: "resolvedBuild", label: "解决版本（解决方案为已解决）", type: "combobox", required: true,
          value: "trunk", options: [{ value: "trunk", label: "主干" }, ...(builds || []).filter(item => item.value && item.value !== "trunk")] },
        { key: "comment", label: "统一备注（{类型} 按每条 Bug 填充）", type: "textarea",
          value: typeof note === "string" && note.trim() ? note : "类型：{类型}\n原因：\n解决：" },
      ],
      onSubmit: values => apply(selected, values, types),
    });
  } catch (error) { reportError(error); }
  finally { resetButton(); }
}

async function loadBugs() {
  const token = ++seq.bugs;
  const loading = $("bugs-loading");
  const table = $("bug-table");
  const empty = $("bugs-empty");
  loading.hidden = false;
  table.hidden = true;
  empty.hidden = true;
  try {
    const result = await rpc("zentao/bugs", {
      productId: state.productId,
      browseType: state.bug.browseType,
      moduleId: state.bug.moduleId,
      page: state.bug.page,
      pageSize: state.bug.pageSize,
      recTotal: state.bug.total,
    });
    if (token !== seq.bugs) return;
    state.bug.total = result.total || 0;
    state.bug.pageTotal = result.pageTotal || 1;
    state.users = result.users || {};
    hideBanner();
    renderBugs(result.items || []);
  } catch (error) {
    if (token !== seq.bugs) return;
    renderBugs([]);
    showBanner(error);
  } finally {
    if (token === seq.bugs) loading.hidden = true;
  }
}

function renderBugs(items) {
  const rows = $("bug-rows");
  const table = $("bug-table");
  const empty = $("bugs-empty");
  rows.textContent = "";
  if (!items.length) {
    table.hidden = true;
    empty.hidden = false;
    renderPager("bug-pager", state.bug, loadBugs);
    return;
  }
  for (const bug of items) {
    const row = document.createElement("tr");
    row.appendChild(el("td", "id", `#${bug.id}`));
    row.appendChild(el("td", "title", bug.title));
    row.appendChild(el("td", null, SEVERITY[bug.severity] || `S${bug.severity}`));
    row.appendChild(el("td", null, bug.pri ? bug.pri : "-"));
    const status = el("td");
    const badge = el("span", "badge " + (bug.status || ""), BUG_STATUS[bug.status] || bug.status || "-");
    status.appendChild(badge);
    row.appendChild(status);
    row.appendChild(el("td", null, displayName(bug.assignedTo, state.users)));
    row.appendChild(el("td", "when", (bug.openedDate || "").slice(0, 16)));
    const actions = el("td", "row-actions");
    const details = el("button", null, "查看");
    details.type = "button";
    details.addEventListener("click", (event) => { event.stopPropagation(); openBug(bug.id); });
    actions.appendChild(details);
    if (!stateReadOnly()) {
      const actionsByStatus = bug.status === "active" ? [["指派", "assign"], ["编辑", "edit"], ["解决", "resolve"]] : [["编辑", "edit"]];
      for (const [label, action] of actionsByStatus) {
        const button = el("button", null, label);
        button.type = "button";
        button.addEventListener("click", (event) => { event.stopPropagation(); openBug(bug.id, action); });
        actions.appendChild(button);
      }
    }
    if (!stateReadOnly() && bug.status === "active" && bug.confirmed === false) {
      const confirm = el("button", "action-confirm", "确认 Bug");
      confirm.type = "button";
      confirm.addEventListener("click", async (event) => {
        event.stopPropagation();
        confirm.disabled = true;
        try {
          await rpc("zentao/bug/confirm", { bugId: bug.id, assignedTo: "", comment: "" });
          showToast("Bug 已确认");
          await loadBugs();
        } catch (error) { reportError(error); }
        finally { confirm.disabled = false; }
      });
      actions.appendChild(confirm);
    }
    row.appendChild(actions);
    row.addEventListener("click", () => openBug(bug.id));
    rows.appendChild(row);
  }
  table.hidden = false;
  empty.hidden = true;
  renderPager("bug-pager", state.bug, loadBugs);
}

function renderPager(elementId, slice, reload) {
  const pager = $(elementId);
  pager.textContent = "";
  const totalPages = Math.max(1, slice.pageTotal || 1);
  const page = Math.min(Math.max(1, slice.page || 1), totalPages);
  const total = slice.total || 0;

  const first = el("button", null, "«");
  first.type = "button";
  first.disabled = page <= 1;
  first.addEventListener("click", () => {
    slice.page = 1;
    reload();
  });

  const prev = el("button", null, "‹");
  prev.type = "button";
  prev.disabled = page <= 1;
  prev.addEventListener("click", () => {
    slice.page = page - 1;
    reload();
  });

  const next = el("button", null, "›");
  next.type = "button";
  next.disabled = page >= totalPages;
  next.addEventListener("click", () => {
    slice.page = page + 1;
    reload();
  });

  const last = el("button", null, "»");
  last.type = "button";
  last.disabled = page >= totalPages;
  last.addEventListener("click", () => {
    slice.page = totalPages;
    reload();
  });

  const info = el("span", null, `第 ${page} / ${totalPages} 页 · 共 ${total} 条`);

  const size = document.createElement("select");
  for (const value of [20, 50, 100]) {
    const option = el("option", null, `每页 ${value}`);
    option.value = String(value);
    if (slice.pageSize === value) option.selected = true;
    size.appendChild(option);
  }
  size.addEventListener("change", () => {
    slice.pageSize = Number(size.value);
    slice.page = 1;
    slice.total = 0;
    reload();
  });

  pager.append(first, prev, info, next, last, el("span", "spacer"), size);
}

async function loadTasks() {
  const token = ++seq.tasks;
  const loading = $("tasks-loading");
  const table = $("task-table");
  const empty = $("tasks-empty");
  loading.hidden = false;
  table.hidden = true;
  empty.hidden = true;
  try {
    const result = await rpc("zentao/testtasks", {
      productId: state.productId,
      scope: state.task.scope,
      status: state.task.status,
      page: state.task.page,
      pageSize: state.task.pageSize,
      recTotal: state.task.total,
    });
    if (token !== seq.tasks) return;
    state.task.total = result.total || 0;
    state.task.pageTotal = result.pageTotal || 1;
    state.taskUsers = result.users || {};
    hideBanner();
    renderTasks(result.items || []);
  } catch (error) {
    if (token !== seq.tasks) return;
    renderTasks([]);
    showBanner(error);
  } finally {
    if (token === seq.tasks) loading.hidden = true;
  }
}

function renderTasks(items) {
  const rows = $("task-rows");
  const table = $("task-table");
  const empty = $("tasks-empty");
  rows.textContent = "";
  if (!items.length) {
    table.hidden = true;
    empty.hidden = false;
    renderPager("task-pager", state.task, loadTasks);
    return;
  }
  for (const task of items) {
    const row = document.createElement("tr");
    row.appendChild(el("td", "id", `#${task.id}`));
    row.appendChild(el("td", "title", task.name));
    const status = el("td");
    status.appendChild(el("span", "badge " + (task.status || ""), TASK_STATUS[task.status] || task.status || "-"));
    row.appendChild(status);
    row.appendChild(el("td", null, displayName(task.owner, state.taskUsers)));
    row.appendChild(el("td", "when", task.begin || "-"));
    row.appendChild(el("td", "when", task.end || "-"));
    row.appendChild(el("td", null, task.buildName || (task.buildId ? String(task.buildId) : "-")));
    const actions = el("td", "row-actions");
    const details = el("button", null, "查看");
    details.type = "button";
    details.addEventListener("click", (event) => { event.stopPropagation(); openTask(task.id); });
    actions.appendChild(details);
    if (!stateReadOnly()) {
      const edit = el("button", null, "编辑");
      edit.type = "button";
      edit.addEventListener("click", async (event) => {
        event.stopPropagation();
        edit.disabled = true;
        try {
          const detail = await rpc("zentao/testtask", { taskId: task.id });
          await openEditTestTask(detail.task || task, detail);
        } catch (error) { reportError(error); }
        finally { edit.disabled = false; }
      });
      actions.appendChild(edit);
    }
    row.appendChild(actions);
    row.addEventListener("click", () => openTask(task.id));
    rows.appendChild(row);
  }
  table.hidden = false;
  empty.hidden = true;
  renderPager("task-pager", state.task, loadTasks);
}

let toastTimer = null;
let modalSubmit = null;
let modalOnChange = null;

function showToast(text) {
  const toast = $("toast");
  toast.textContent = text;
  toast.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    toast.hidden = true;
  }, 4000);
}

function userOptions(users, includeEmpty) {
  const options = includeEmpty ? [{ value: "", label: "未指派" }] : [];
  for (const account of Object.keys(users || {})) {
    if (!account) continue;
    options.push({ value: account, label: displayName(account, users) });
  }
  return options;
}

function buildField(field) {
  if (field.type === "combobox") return buildCombobox(field);
  if (field.type === "richtext") return buildRichText(field);
  const wrapper = el("label", "field");
  wrapper.appendChild(el("span", null, field.label + (field.required ? " *" : "")));
  let input;
  if (field.type === "select") {
    input = document.createElement("select");
    for (const option of field.options || []) {
      const node = el("option", null, option.label);
      node.value = String(option.value);
      if (String(option.value) === String(field.value ?? "")) node.selected = true;
      input.appendChild(node);
    }
    // Native selects must announce changes the same way comboboxes do, so
    // openModal's onChange sees them.
    input.addEventListener("change", () => {
      const chosen = (field.options || []).find((option) => String(option.value) === String(input.value));
      const detail = { key: field.key, value: input.value, label: chosen ? chosen.label : "" };
      const comboEvent = document.createEvent("CustomEvent");
      comboEvent.initCustomEvent("combochange", true, false, detail);
      wrapper.dispatchEvent(comboEvent);
    });
  } else if (field.type === "textarea") {
    input = document.createElement("textarea");
    input.textContent = field.value || "";
  } else {
    input = document.createElement("input");
    input.type = field.type || "text";
    input.value = field.value ?? "";
  }
  input.name = field.key;
  if (field.placeholder) input.placeholder = field.placeholder;
  if (field.required) input.required = true;
  wrapper.appendChild(input);
  return wrapper;
}

let comboboxCount = 0;
function buildCombobox(field) {
  const wrapper = el("label", "field");
  wrapper.dataset.field = field.key;
  if (field.label) wrapper.appendChild(el("span", null, field.label + (field.required ? " *" : "")));
  const box = el("div", "combo");
  const text = document.createElement("input");
  text.type = "text";
  text.autocomplete = "off";
  text.placeholder = field.placeholder || "输入以筛选";
  text.setAttribute("role", "combobox");
  text.setAttribute("aria-label", field.label || text.placeholder);
  text.setAttribute("aria-autocomplete", "list");
  text.setAttribute("aria-expanded", "false");
  const hidden = document.createElement("input");
  hidden.type = "hidden";
  hidden.name = field.key;
  hidden.value = field.value ?? "";
  if (field.required) hidden.dataset.required = "1";
  hidden.dataset.label = field.label;
  const list = el("div", "combo-list");
  list.id = "combo-list-" + ++comboboxCount;
  list.setAttribute("role", "listbox");
  text.setAttribute("aria-controls", list.id);
  list.hidden = true;
  let matches = [];
  let active = -1;
  let previous = hidden.value;

  const optionsOf = () => (typeof field.options === "function" ? field.options() : field.options || []);
  const syncText = () => {
    const current = optionsOf().find((option) => String(option.value) === String(hidden.value));
    text.value = current ? current.label : "";
  };
  const hide = () => {
    list.hidden = true;
    active = -1;
    text.setAttribute("aria-expanded", "false");
    text.removeAttribute("aria-activedescendant");
  };
  const choose = (option) => {
    hidden.value = option.value;
    previous = hidden.value;
    text.value = option.label;
    hide();
    if (typeof field.onSelect === "function") field.onSelect(option.value, option);
    const detail = { key: field.key, value: option.value, label: option.label };
    wrapper.dispatchEvent(new CustomEvent("combochange", { bubbles: true, detail }));
  };
  const render = (query) => {
    hide();
    list.textContent = "";
    const needle = (query || "").trim().toLowerCase();
    matches = optionsOf()
      .filter((option) => !needle || option.label.toLowerCase().includes(needle) || String(option.value) === needle)
      .slice(0, 50);
    if (!matches.length) return;
    for (const [index, option] of matches.entries()) {
      const item = el("div", "combo-item", option.label);
      item.id = list.id + "-" + index;
      item.setAttribute("role", "option");
      item.setAttribute("aria-selected", "false");
      item.addEventListener("mousedown", (event) => {
        event.preventDefault();
        choose(option);
      });
      list.appendChild(item);
    }
    list.hidden = false;
    text.setAttribute("aria-expanded", "true");
  };
  text.addEventListener("focus", () => { previous = hidden.value; render(""); });
  text.addEventListener("input", () => {
    hidden.value = "";
    render(text.value);
  });
  text.addEventListener("keydown", (event) => {
    if (event.isComposing || event.keyCode === 229) return;
    if (event.key === "Enter") {
      event.preventDefault();
      if (!list.hidden && matches.length) choose(matches[active < 0 ? 0 : active]);
      return;
    }
    if (event.key === "Escape" && (!list.hidden || text.value !== "" && !hidden.value)) {
      event.preventDefault();
      event.stopPropagation();
      hide();
      hidden.value = previous;
      syncText();
      return;
    }
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    event.preventDefault();
    if (list.hidden) render(hidden.value ? "" : text.value);
    if (list.hidden) return;
    if (active >= 0) list.children[active].setAttribute("aria-selected", "false");
    active = event.key === "ArrowDown" ? Math.min(active + 1, matches.length - 1)
      : active < 0 ? matches.length - 1 : Math.max(active - 1, 0);
    const item = list.children[active];
    item.setAttribute("aria-selected", "true");
    text.setAttribute("aria-activedescendant", item.id);
    item.scrollIntoView({ block: "nearest" });
  });
  text.addEventListener("blur", () => {
    hide();
    syncText();
  });
  wrapper._setValue = (value) => {
    const match = optionsOf().find((option) => String(option.value) === String(value));
    hidden.value = match ? match.value : "";
    text.value = match ? match.label : "";
  };
  wrapper._select = (value) => {
    const match = optionsOf().find((option) => String(option.value) === String(value));
    hidden.value = match ? match.value : "";
    text.value = match ? match.label : "";
    if (typeof field.onSelect === "function") field.onSelect(hidden.value, match || null);
  };
  wrapper._setOptions = (next, preferred) => {
    hide();
    field.options = next;
    const pick = (preferred !== undefined ? preferred : hidden.value);
    const exists = (next || []).some((option) => String(option.value) === String(pick));
    hidden.value = exists ? pick : ((next && next[0] && next[0].value) || "");
    previous = hidden.value;
    syncText();
  };
  box.append(text, hidden, list);
  wrapper.appendChild(box);
  syncText();
  return wrapper;
}

// 富文本字段：工具栏 + contenteditable，可切到源码；值始终以清洗后的 HTML 存在 hidden 里。
const RICH_TOOLS = [
  { cmd: "bold", label: "B", title: "加粗", className: "rt-bold" },
  { cmd: "italic", label: "I", title: "斜体", className: "rt-italic" },
  { cmd: "underline", label: "U", title: "下划线", className: "rt-underline" },
  { cmd: "insertUnorderedList", label: "• 列表", title: "无序列表" },
  { cmd: "insertOrderedList", label: "1. 列表", title: "有序列表" },
  { cmd: "link", label: "链接", title: "插入链接" },
  { cmd: "code", label: "</>", title: "代码块" },
  { cmd: "table", label: "表格", title: "插入 3×3 表格" },
  { cmd: "clear", label: "清除格式", title: "清除格式" },
];
const RICH_TABLE = "<table><tbody>" +
  "<tr><td>字段</td><td>内容</td></tr><tr><td></td><td></td></tr><tr><td></td><td></td></tr>" +
  "</tbody></table><p><br></p>";

function buildRichText(field) {
  const wrapper = el("label", "field richtext");
  wrapper.dataset.field = field.key;
  if (field.label) wrapper.appendChild(el("span", null, field.label + (field.required ? " *" : "")));

  const hidden = document.createElement("input");
  hidden.type = "hidden";
  hidden.name = field.key;
  hidden.value = normalizeRich(field.value ?? "");
  if (field.required) hidden.dataset.required = "1";
  hidden.dataset.label = field.label;

  const bar = el("div", "rt-toolbar");
  const editor = el("div", "rt-editor");
  editor.setAttribute("contenteditable", "true");
  editor.dataset.placeholder = field.placeholder || "支持富文本，可直接粘贴网页内容";
  editor.innerHTML = hidden.value;
  const source = document.createElement("textarea");
  source.className = "rt-source";
  source.hidden = true;
  source.value = hidden.value;

  const inSourceMode = () => !source.hidden;
  const syncFromEditor = () => {
    if (inSourceMode()) return;
    hidden.value = normalizeRich(editor.innerHTML);
  };
  wrapper._sync = () => {
    if (inSourceMode()) hidden.value = normalizeRich(source.value);
    else syncFromEditor();
  };
  wrapper._setValue = (value) => {
    hidden.value = normalizeRich(value ?? "");
    editor.innerHTML = hidden.value;
    source.value = hidden.value;
  };

  // 内联的链接输入行：沙箱 iframe 里 window.prompt 可能被拦，所以自己做一个。
  const promptRow = el("div", "rt-prompt");
  promptRow.hidden = true;
  const promptInput = document.createElement("input");
  promptInput.type = "text";
  promptInput.placeholder = "https://…";
  const promptOk = el("button", "rt-ok", "插入");
  const promptCancel = el("button", null, "取消");
  promptOk.type = "button";
  promptCancel.type = "button";
  promptRow.append(promptInput, promptOk, promptCancel);

  const insertLink = () => {
    const url = (promptInput.value || "").trim();
    promptRow.hidden = true;
    promptInput.value = "";
    if (!url) return;
    const text = editor.ownerDocument.getSelection().toString();
    editor.focus();
    if (text) {
      document.execCommand("createLink", false, url);
    } else {
      document.execCommand("insertHTML", false, `<a href="${url.replace(/"/g, "&quot;")}">${url}</a>`);
    }
    syncFromEditor();
  };
  promptOk.addEventListener("mousedown", (event) => { event.preventDefault(); insertLink(); });
  promptCancel.addEventListener("mousedown", (event) => {
    event.preventDefault();
    promptRow.hidden = true;
    promptInput.value = "";
    editor.focus();
  });

  const runTool = (tool) => {
    if (tool.cmd === "link" || tool.cmd === "table" || tool.cmd === "code") {
      const selection = editor.ownerDocument.getSelection().toString();
      editor.focus();
      if (tool.cmd === "link") {
        promptRow.hidden = false;
        promptInput.focus();
        return;
      }
      if (tool.cmd === "table") {
        document.execCommand("insertHTML", false, RICH_TABLE);
      } else {
        const code = selection ? selection.replace(/[<>&]/g, (ch) => ({ "<": "&lt;", ">": "&gt;", "&": "&amp;" }[ch])) : "代码";
        document.execCommand("insertHTML", false, `<pre>${code}</pre><p><br></p>`);
      }
    } else if (tool.cmd === "clear") {
      document.execCommand("removeFormat", false, null);
      document.execCommand("formatBlock", false, "p");
    } else {
      document.execCommand(tool.cmd, false, null);
    }
    syncFromEditor();
  };

  const formatButtons = [];
  for (const tool of RICH_TOOLS) {
    const button = el("button", "rt-btn" + (tool.className ? " " + tool.className : ""), tool.label);
    button.type = "button";
    button.title = tool.title;
    // mousedown + preventDefault 才能留住编辑器里的选区。
    button.addEventListener("mousedown", (event) => { event.preventDefault(); runTool(tool); });
    bar.appendChild(button);
    formatButtons.push(button);
  }

  // 源码模式给 textarea 按内容撑高（CSS 的 min-height 只是下限）。
  const fitSource = () => {
    if (source.hidden) return;
    source.style.height = "auto";
    source.style.height = Math.min(Math.max(source.scrollHeight + 4, 260), 560) + "px";
  };

  const toggle = el("button", "rt-btn rt-toggle", "</> 源码");
  toggle.type = "button";
  toggle.title = "切换 HTML 源码";
  toggle.addEventListener("mousedown", (event) => {
    event.preventDefault();
    if (inSourceMode()) {
      hidden.value = normalizeRich(source.value);
      editor.innerHTML = hidden.value;
      source.hidden = true;
      editor.hidden = false;
      toggle.classList.remove("on");
      for (const button of formatButtons) button.disabled = false;
    } else {
      syncFromEditor();
      source.value = hidden.value;
      source.hidden = false;
      editor.hidden = true;
      toggle.classList.add("on");
      // 源码模式下格式按钮作用于隐藏的编辑器，先禁用免得误操作。
      for (const button of formatButtons) button.disabled = true;
      promptRow.hidden = true;
      fitSource();
      source.focus();
    }
  });
  bar.appendChild(toggle);

  editor.addEventListener("input", syncFromEditor);
  editor.addEventListener("blur", syncFromEditor);
  source.addEventListener("input", () => { hidden.value = normalizeRich(source.value); fitSource(); });
  // 粘贴统一走白名单：网页里带进来的 script/on* 和行内样式都不会落库。
  editor.addEventListener("paste", (event) => {
    const data = event.clipboardData;
    if (!data) return;
    event.preventDefault();
    const html = data.getData("text/html");
    const text = data.getData("text/plain");
    document.execCommand("insertHTML", false, html ? normalizeRich(html) : textToHtml(text));
    syncFromEditor();
  });

  const box = el("div", "rt-box");
  box.append(bar, promptRow, editor, source);
  wrapper.append(hidden, box);
  return wrapper;
}

// 禅道返回的站内链接是相对路径（/pro/story-view-…），插件 iframe 会把它当成
// 自己的资源路径解析，所以渲染时先还原成绝对地址，再把点击交给宿主。
function prepareLinks(root) {
  if (!state.baseUrl) return; // 还不知道连接根地址就保持原样，别编一个假域名出来
  for (const link of root.querySelectorAll("a[href]")) {
    const href = link.getAttribute("href");
    if (!href || /^(?:https?:|mailto:|#)/i.test(href)) continue;
    try {
      link.setAttribute("href", new URL(href, state.baseUrl).href);
    } catch (error) {
      /* 解析不了就保持原样 */
    }
  }
}

// 宿主对 sandbox iframe 里的链接不做任何处理：不管它，工作台自己就导航过去了，
// 禅道没有登录态就落到登录页，插件界面被顶掉。所以点击必须自己接管——
// 阻止导航，再用宿主 openUrl 丢给系统浏览器。
let lastLinkOpen = { url: "", at: 0, pending: false };
// 宿主打开前会弹确认框，等待期间很容易被当成"没反应"而重复点击，
// 因此同一条链接在打开中或冷却期内都不再处理。
const LINK_COOLDOWN_MS = 4000;

function copyLink(url) {
  if (host && typeof host.copy === "function") host.copy(url);
  else if (navigator.clipboard) navigator.clipboard.writeText(url);
  showToast("链接已复制：" + url);
}

function interceptLinks(event) {
  const link = event.target && event.target.closest ? event.target.closest("a[href]") : null;
  if (!link) return;
  const href = link.getAttribute("href");
  if (!href || href.charAt(0) === "#") return; // 锚点在页面内跳，不用管
  event.preventDefault();
  if (!/^https?:\/\//i.test(href)) {
    // 相对地址交给宿主没意义（它没有连接上下文），直接复制给用户。
    copyLink(href);
    return;
  }
  const now = Date.now();
  if (lastLinkOpen.url === href && (lastLinkOpen.pending || now - lastLinkOpen.at < LINK_COOLDOWN_MS)) {
    showToast("这条链接正在打开，请先处理确认提示");
    return;
  }
  lastLinkOpen = { url: href, at: now, pending: true };
  const capabilities = host && host.capabilities;
  const canOpen = host && typeof host.openUrl === "function" &&
    !(capabilities && capabilities.openUrl === false);
  if (!canOpen) {
    lastLinkOpen.pending = false;
    copyLink(href);
    return;
  }
  Promise.resolve(host.openUrl(href)).then((result) => {
    if (result && result.opened === false) copyLink(href);
  }).catch(() => copyLink(href)).finally(() => {
    lastLinkOpen.pending = false;
  });
}

// 该实例的「操作系统」是问题大类，与 Bug 类型一一对应；选类型时自动带出。
function syncOSByType(options, bugType) {
  const wrapper = $("modal-body").querySelector('[data-field="os"]');
  const os = (options.osByType || {})[bugType];
  if (wrapper && wrapper._select && os) wrapper._select(os);
}

function mountCombo(containerId, options) {
  const container = $(containerId);
  if (!container) return null;
  container.textContent = "";
  const control = buildCombobox(Object.assign({ key: containerId, label: "" }, options));
  container.appendChild(control);
  return control;
}

function openModal({ title, fields, submitLabel, onSubmit, onChange }) {
  const body = $("modal-body");
  body.textContent = "";
  for (const field of fields) body.appendChild(buildField(field));
  const initial = modalValues();
  const connectionId = state.connectionId;
  $("modal-title").textContent = title;
  $("modal-submit").textContent = submitLabel || "提交";
  $("modal-error").hidden = true;
  modalSubmit = (values) => {
    if (state.connectionId !== connectionId) throw new Error("连接已更改，请重新打开表单");
    return onSubmit(values, Object.fromEntries(Object.entries(values).filter(([key, val]) => val !== initial[key])));
  };
  modalOnChange = onChange || null;
  $("modal").hidden = false;
  const first = body.querySelector("input, textarea, select");
  if (first && typeof first.focus === "function") first.focus();
}

function closeModal() {
  $("modal").hidden = true;
  modalSubmit = null;
  modalOnChange = null;
}

function dismissModal() {
  if (!$("modal-submit").disabled) closeModal();
}

function modalValues() {
  // 富文本字段的内容在 contenteditable 里，提交前先同步回 hidden。
  for (const node of $("modal-form").querySelectorAll("[data-field]")) {
    if (typeof node._sync === "function") node._sync();
  }
  const values = {};
  for (const element of $("modal-form").querySelectorAll("input, select, textarea")) {
    if (element.name) values[element.name] = element.value;
  }
  return values;
}

async function submitModal(event) {
  event.preventDefault();
  if (!modalSubmit || $("modal-submit").disabled) return;
  const values = modalValues();
  for (const required of $("modal-form").querySelectorAll('input[type=hidden][data-required]')) {
    if (!required.value) {
      $("modal-error").textContent = `${required.dataset.label || "字段"}不能为空`;
      $("modal-error").hidden = false;
      return;
    }
  }
  $("modal-submit").disabled = true;
  try {
    await modalSubmit(values);
    closeModal();
  } catch (error) {
    const parsed = normalizeError(error);
    $("modal-error").textContent =
      (ERROR_TEXT[parsed.kind] || "操作失败") + (parsed.detail ? `（${parsed.detail}）` : "");
    $("modal-error").hidden = false;
  } finally {
    $("modal-submit").disabled = false;
  }
}

async function ensureBugOptions() {
  if (state.bugOptions && state.bugOptions.productId === state.productId) return state.bugOptions;
  const { productId, connectionId } = state;
  const options = await rpc("zentao/bug/create/options", { productId });
  if (state.productId !== productId || state.connectionId !== connectionId) throw new Error("产品或连接已切换，请重新打开表单");
  options.productId = productId;
  state.bugOptions = options;
  return options;
}

function isoDate(offsetDays) {
  const date = new Date();
  date.setDate(date.getDate() + offsetDays);
  return date.toISOString().slice(0, 10);
}

async function ensureTestOptions() {
  if (state.testOptions && state.testOptions.productId === state.productId) return state.testOptions;
  const { productId, connectionId } = state;
  const options = await rpc("zentao/testtask/form-options", { productId });
  if (state.productId !== productId || state.connectionId !== connectionId) throw new Error("产品或连接已切换，请重新打开表单");
  options.productId = productId;
  state.testOptions = options;
  return options;
}

function testTaskProjectChange(productId) {
  let sequence = 0;
  return async (change) => {
    if (change.key !== "projectId") return;
    const token = ++sequence;
    const body = $("modal-body");
    const project = body.querySelector('[data-field="projectId"] input[type="hidden"]');
    const build = body.querySelector('[data-field="buildId"]');
    if (!build || !project) return;
    build._setOptions([], "");
    try {
      const options = await rpc("zentao/project/builds", { productId, projectId: Number(change.value) });
      if (token !== sequence || $("modal").hidden || body.querySelector('[data-field="buildId"]') !== build || project.value !== String(change.value)) return;
      if (!Array.isArray(options)) throw new Error("无法读取版本列表");
      build._setOptions([{ value: "", label: "请选择版本" }, ...options.filter((item) => item.value && item.value !== "trunk")], "");
    } catch (error) {
      if (token === sequence && !$("modal").hidden && body.querySelector('[data-field="buildId"]') === build) reportError(error);
    }
  };
}

async function taskBuildOptions(productId, projectId, current) {
  if (!Number(projectId)) return current ? [current] : [];
  try {
    const options = await rpc("zentao/project/builds", { productId, projectId: Number(projectId) });
    if (current && !options.some((item) => String(item.value) === String(current.value))) return [current, ...options];
    return options;
  } catch (error) {
    reportError(error);
    return current ? [current] : [];
  }
}

async function openCreateTestTask(preset = {}) {
  let options;
  try {
    options = await ensureTestOptions();
  } catch (error) {
    reportError(error);
    return;
  }
  const projects = (options.projects || []).filter((item) => item.value);
  const builds = await taskBuildOptions(state.productId, preset.projectId, preset.build);
  const owners = (options.owners || []).filter((item) => item.value);
  const priorities = (options.priorities || []).filter((item) => item.value !== "");


  openModal({
    title: "提交测试",
    submitLabel: "提交",
    onChange: testTaskProjectChange(state.productId),
    fields: [
      { key: "name", label: "名称", required: true, placeholder: "例如：V1.2 回归测试" },
      { key: "projectId", label: "所属迭代", type: "combobox", required: true, options: projects, value: preset.projectId || "", placeholder: "请选择所属迭代" },
      { key: "buildId", label: "版本", type: "combobox", required: true, options: builds, value: preset.build?.value || "", placeholder: "请选择版本" },
      { key: "owner", label: "负责人", type: "combobox", required: true, options: owners, placeholder: "请选择负责人" },
      { key: "pri", label: "优先级", type: "select", options: priorities, value: priorities.length ? priorities[0].value : "" },
      { key: "begin", label: "开始日期", type: "date", required: true, value: isoDate(0) },
      { key: "end", label: "结束日期", type: "date", required: true, value: isoDate(7) },
      { key: "desc", label: "版本描述", type: "richtext", placeholder: "支持富文本：需求地址、关联任务、改动点…" },
    ],
    onSubmit: async (values) => {
      await rpc("zentao/testtask/create", {
        productId: state.productId,
        projectId: Number(values.projectId) || 0,
        buildId: Number(values.buildId) || 0,
        owner: values.owner,
        pri: Number(values.pri) || 0,
        begin: values.begin,
        end: values.end,
        name: values.name,
        desc: values.desc,
      });
      showToast("测试单已提交");
      loadTasks();
    },
  });
}

async function openEditTestTask(task, detail) {
  let options;
  try {
    options = await ensureTestOptions();
  } catch (error) {
    reportError(error);
    return;
  }
  const projects = (options.projects || []).filter((item) => item.value);
  const currentBuild = task.buildId ? { value: String(task.buildId), label: task.buildName || "#" + task.buildId } : null;
  const builds = await taskBuildOptions(state.productId, task.projectId, currentBuild);
  const owners = (options.owners || []).filter((item) => item.value);
  const priorities = (options.priorities || []).filter((item) => item.value !== "");
  openModal({
    title: `编辑测试单 #${task.id}`,
    submitLabel: "保存",
    onChange: testTaskProjectChange(state.productId),
    fields: [
      { key: "name", label: "名称", required: true, value: task.name },
      { key: "projectId", label: "所属迭代", type: "combobox", required: true, options: projects, value: String(task.projectId || "") },
      { key: "buildId", label: "版本", type: "combobox", required: true, options: builds, value: String(task.buildId || "") },
      { key: "owner", label: "负责人", type: "combobox", options: owners, value: task.owner || "" },
      { key: "pri", label: "优先级", type: "select", options: priorities, value: String(task.pri ?? "") },
      { key: "status", label: "状态", type: "select", options: [
        { value: "wait", label: "未开始" }, { value: "doing", label: "进行中" },
        { value: "done", label: "完成" }, { value: "blocked", label: "已阻塞" },
      ], value: task.status },
      { key: "begin", label: "开始日期", type: "date", required: true, value: (task.begin || "").slice(0, 10) },
      { key: "end", label: "结束日期", type: "date", required: true, value: (task.end || "").slice(0, 10) },
      { key: "desc", label: "版本描述", type: "richtext", value: detail.desc ?? task.desc ?? "" },
    ],
    onSubmit: async (_values, changes) => {
      if (!Object.keys(changes).length) return;
      for (const key of ["projectId", "buildId", "pri"]) if (key in changes) changes[key] = Number(changes[key]);
      await rpc("zentao/testtask/edit", { taskId: task.id, ...changes });
      showToast("测试单已保存");
      loadTasks();
      openTask(task.id);
    },
  });
}

async function runSearch(page) {
  const keyword = ($("bug-search").value || "").trim();
  if (!keyword) return;
  state.search.active = true;
  updateBulkBugVisibility();
  state.search.keyword = keyword;
  state.search.page = page || 1;
  $("search-view").hidden = false;
  $("bug-table").hidden = true;
  $("bugs-empty").hidden = true;
  $("bug-pager").hidden = true;
  $("bug-clear-search").hidden = false;
  $("search-loading").hidden = false;
  $("search-empty").hidden = true;
  try {
    const result = await rpc("zentao/search", {
      keyword,
      type: "bug",
      page: state.search.page,
      recTotal: state.search.page > 1 ? state.search.total : 0,
    });
    state.search.total = result.total || 0;
    state.search.pageTotal = result.pageTotal || 1;
    renderSearch(result.items || []);
  } catch (error) {
    renderSearch([]);
    reportError(error);
  } finally {
    $("search-loading").hidden = true;
  }
}

function renderSearch(items) {
  const rows = $("search-rows");
  rows.textContent = "";
  if (!items.length) {
    $("search-table").hidden = true;
    $("search-empty").hidden = false;
  } else {
    $("search-table").hidden = false;
    $("search-empty").hidden = true;
    for (const item of items) {
      const row = document.createElement("tr");
      row.appendChild(el("td", "id", `#${item.id}`));
      row.appendChild(el("td", "title", item.title));
      row.appendChild(el("td", null, item.type === "bug" ? "Bug" : item.type));
      if (item.type === "bug") {
        row.addEventListener("click", () => openBug(item.id));
      } else {
        row.className = "disabled-row";
      }
      rows.appendChild(row);
    }
  }
  const pager = $("search-pager");
  pager.textContent = "";
  pager.append(
    el("span", null, `共 ${state.search.total} 条 · 第 ${state.search.page} / ${Math.max(1, state.search.pageTotal)} 页`),
  );
  const prev = el("button", null, "‹ 上一页");
  prev.type = "button";
  prev.disabled = state.search.page <= 1;
  prev.addEventListener("click", () => runSearch(state.search.page - 1));
  const next = el("button", null, "下一页 ›");
  next.type = "button";
  next.disabled = state.search.page >= Math.max(1, state.search.pageTotal);
  next.addEventListener("click", () => runSearch(state.search.page + 1));
  pager.append(prev, next);
}

function clearSearch() {
  state.search.active = false;
  updateBulkBugVisibility();
  state.search.keyword = "";
  $("bug-search").value = "";
  $("search-view").hidden = true;
  $("search-pager").textContent = "";
  $("bug-clear-search").hidden = true;
  $("bug-table").hidden = false;
  $("bug-pager").hidden = false;
  loadBugs();
}

async function exportBugs() {
  try {
    const result = await rpc("zentao/bugs/export", {
      productId: state.productId,
      browseType: state.bug.browseType,
      moduleId: state.bug.moduleId,
      limit: 1000,
    });
    await saveCsv(result.csv || "", result.filename || "zentao-bugs.csv");
  } catch (error) {
    reportError(error);
  }
}

async function saveCsv(csv, filename) {
  const plugin = window.dbxPlugin;
  try {
    const transfer = plugin.fileTransfer;
    if (transfer && typeof transfer.beginSave === "function") {
      const bytes = new TextEncoder().encode(csv);
      const target = await transfer.beginSave({ name: filename, contentType: "text/csv", size: bytes.length });
      if (target === null) return;
      const handleId = target.handleId;
      let offset = 0;
      while (offset < bytes.length) {
        const result = await transfer.write(handleId, offset, bytes.slice(offset));
        if (!result || typeof result.nextOffset !== "number") break;
        offset = result.nextOffset;
      }
      await transfer.finish(handleId);
      showToast(`已导出 ${filename}`);
      return;
    }
  } catch (error) {
    showBanner("文件保存失败，已改用剪贴板：" + String(error && error.message ? error.message : error));
  }
  try {
    await plugin.copy(csv);
    showToast("CSV 已复制到剪贴板（宿主未提供文件保存）");
  } catch (error) {
    showBanner("导出失败：宿主不支持保存文件或剪贴板");
  }
}

async function openCreateBug() {
  let options;
  try {
    options = await ensureBugOptions();
  } catch (error) {
    reportError(error);
    return;
  }
  let users = state.users;
  if (!Object.keys(users || {}).length) {
    try {
      users = (await rpc("zentao/users", { productId: state.productId })) || {};
    } catch (error) {
      users = {};
    }
  }
  const types = (options.types || []).filter((item) => item.value);
  const severities = (options.severities || []).filter((item) => item.value !== "");
  const priorities = (options.priorities || []).filter((item) => item.value !== "");
  const modules = (options.modules || []).filter((item) => item.value && item.value !== "0");
  const projects = (options.projects || []).filter((item) => item.value);
  const osOptions = (options.os || []).filter((item) => item.value !== "");
  const browsers = (options.browsers || []).filter((item) => item.value !== "");
  const stories = (options.stories || []).filter((item) => item.value !== "");
  const mailTos = (options.mailTos || []).filter((item) => item.value !== "");
  let selection = 0;
  openModal({
    title: "新建 Bug",
    submitLabel: "创建",
    onChange: async (change) => {
      if (change.key === "type") {
        syncOSByType(options, change.value);
        return;
      }
      if (change.key !== "projectId") return;
      const token = ++selection;
      const buildWrapper = $("modal-body").querySelector('[data-field="openedBuild"]');
      const taskWrapper = $("modal-body").querySelector('[data-field="taskId"]');
      const current = () => token === selection && buildWrapper?.isConnected && !$("modal").hidden;
      buildWrapper._setOptions([], "");
      taskWrapper._setOptions([], "");
      const projectId = Number(change.value);
      const trunk = { value: "trunk", label: "主干" };
      try {
        const next = await rpc("zentao/project/builds", { productId: state.productId, projectId });
        if (!current()) return;
        buildWrapper._setOptions([trunk, ...next], options.defaultBuild || "trunk");
      } catch (error) {
        if (!current()) return;
        buildWrapper._setOptions([trunk], "trunk");
        reportError(error);
      }
      try {
        const nextTasks = await rpc("zentao/tasks", { projectId });
        if (current()) taskWrapper._setOptions([{value:"",label:"无"}, ...nextTasks.filter((item) => item.value)], "");
      } catch (error) {
        if (current()) taskWrapper._setOptions([], "");
      }
    },
    fields: [
      { key: "title", label: "标题", required: true, placeholder: "一句话描述问题" },
      { key: "projectId", label: "所属迭代", type: "combobox", required: true, options: projects, placeholder: "请选择所属迭代" },
      { key: "moduleId", label: "模块", type: "combobox", required: true, options: modules },
      { key: "type", label: "类型", type: "select", required: true, options: types },
      { key: "severity", label: "严重程度", type: "select", required: true, options: severities, value: severities.length ? severities[severities.length - 1].value : "" },
      { key: "pri", label: "优先级", type: "select", required: true, options: priorities, value: priorities.length ? priorities[1]?.value || priorities[0].value : "" },
      { key: "assignedTo", label: "指派给", type: "combobox", options: userOptions(users, true) },
      { key: "openedBuild", label: "影响版本", type: "combobox", required: true, placeholder: "请选择影响版本" },
      { key: "deadline", label: "截止日期", type: "date" },
      { key: "os", label: "操作系统", type: "combobox", required: true, options: osOptions },
      { key: "browser", label: "浏览器", type: "combobox", options: browsers },
      { key: "storyId", label: "相关需求", type: "combobox", options: stories },
      { key: "taskId", label: "相关任务", type: "combobox" },
      { key: "keywords", label: "关键词", placeholder: "多个关键词用空格分隔" },
      { key: "mailto", label: "抄送给", type: "combobox", options: mailTos },
      { key: "steps", label: "复现步骤", type: "richtext", required: true, placeholder: "支持富文本：可直接粘贴网页内容，列表/表格/代码块都会保留" },
    ],
    onSubmit: async (values) => {
      const result = await rpc("zentao/bug/create", {
        productId: state.productId,
        title: values.title,
        moduleId: Number(values.moduleId) || 0,
        projectId: Number(values.projectId) || 0,
        type: values.type,
        severity: Number(values.severity) || 0,
        pri: Number(values.pri) || 0,
        assignedTo: values.assignedTo,
        openedBuild: values.openedBuild,
        deadline: values.deadline,
        os: values.os,
        browser: values.browser,
        storyId: Number(values.storyId) || 0,
        taskId: Number(values.taskId) || 0,
        keywords: values.keywords,
        mailto: values.mailto,
        steps: values.steps,
      });
      showToast(result.bugId ? `已创建 Bug #${result.bugId}` : "Bug 已创建");
      loadBugs();
      if (result.bugId) setTimeout(() => openBug(result.bugId), 300);
    },
  });
}

function bugActions(bug, users, detailRef) {
  const row = el("div", "actions-row");
  const assign = el("button", null, "指派");
  assign.dataset.action = "assign";
  assign.type = "button";
  assign.addEventListener("click", () => {
    openModal({
      title: `指派 Bug #${bug.id}`,
      submitLabel: "指派",
      fields: [
        { key: "assignedTo", label: "指派给", type: "combobox", required: true, options: userOptions(users, false) },
        { key: "comment", label: "备注", type: "textarea" },
      ],
      onSubmit: async (values) => {
        await rpc("zentao/bug/assign", { bugId: bug.id, assignedTo: values.assignedTo, comment: values.comment });
        showToast("已指派");
        loadBugs();
        openBug(bug.id);
      },
    });
  });
  const resolve = el("button", null, "解决");
  resolve.dataset.action = "resolve";
  resolve.type = "button";
  resolve.addEventListener("click", async () => {
    let builds = [];
    try {
      builds = bug.projectId
        ? await rpc("zentao/project/builds", { productId: bug.productId, projectId: Number(bug.projectId) })
        : await rpc("zentao/builds", { productId: bug.productId });
    } catch (error) {
      builds = [];
    }
    let trunk = builds.find((item) => item.label === "主干" || item.value === "trunk");
    if (!trunk) {
      trunk = { value: "trunk", label: "主干" };
      builds = [trunk, ...builds];
    }
    const noteKey = `resolve-note:${state.connectionId}:${state.user.account}`;
    const note = await storageGet(noteKey);
    const bugType = (detailRef && detailRef.typeLabel) || bug.type || "";
    const template = typeof note === "string" && note.trim() ? note : "类型：{类型}\n原因：\n解决：";
    openModal({
      title: `解决 Bug #${bug.id}`,
      submitLabel: "解决",
      fields: [
        {
          key: "resolution", label: "解决方案", type: "select", required: true,
          options: [
            { value: "fixed", label: "已解决" },
            { value: "bydesign", label: "设计如此" },
            { value: "duplicate", label: "重复 Bug" },
            { value: "external", label: "外部原因" },
            { value: "notrepro", label: "无法重现" },
            { value: "postponed", label: "延期处理" },
            { value: "willnotfix", label: "不予解决" },
          ],
        },
        { key: "resolvedBuild", label: "解决版本", type: "combobox", required: true, options: builds, value: trunk ? String(trunk.value) : "", placeholder: "请选择解决版本" },
        { key: "duplicateBug", label: "重复的 Bug ID（仅重复时填）", type: "number" },
        { key: "comment", label: "备注", type: "textarea", value: template.replaceAll("{类型}", () => bugType) },
        { key: "saveNote", label: "以后解决 Bug 的备注", type: "select", value: "", options: [
          { value: "", label: "仅用于本次解决" }, { value: "save", label: "将本次备注设为当前连接的模板" },
          { value: "reset", label: "恢复默认三行模板" },
        ] },
      ],
      onSubmit: async (values) => {
        await rpc("zentao/bug/resolve", {
          bugId: bug.id,
          resolution: values.resolution,
          resolvedBuild: values.resolvedBuild,
          duplicateBug: Number(values.duplicateBug) || 0,
          comment: values.comment,
        });
        if (values.saveNote === "save") {
          const saved = bugType ? values.comment.replace(`类型：${bugType}`, "类型：{类型}") : values.comment;
          await storageSet(noteKey, saved);
        } else if (values.saveNote === "reset") await storageSet(noteKey, "");
        showToast("已解决");
        loadBugs();
        openBug(bug.id);
      },
    });
  });
  const close = el("button", null, "关闭");
  close.type = "button";
  close.addEventListener("click", () => {
    openModal({
      title: `关闭 Bug #${bug.id}`,
      submitLabel: "关闭",
      fields: [{ key: "comment", label: "备注", type: "textarea" }],
      onSubmit: async (values) => {
        await rpc("zentao/bug/close", { bugId: bug.id, comment: values.comment });
        showToast("已关闭");
        loadBugs();
        openBug(bug.id);
      },
    });
  });
  const edit = el("button", null, "编辑");
  edit.dataset.action = "edit";
  edit.type = "button";
  edit.addEventListener("click", () => openEditBug(bug, detailRef));

  row.append(assign, edit);
  if (bug.status === "active") row.appendChild(resolve);
  if (bug.status !== "closed") row.appendChild(close);
  if (bug.status === "active" && bug.confirmed === false) {
    const confirm = el("button", null, "确认");
    confirm.type = "button";
    confirm.addEventListener("click", () => {
      openModal({
        title: `确认 Bug #${bug.id}`,
        submitLabel: "确认",
        fields: [
          { key: "assignedTo", label: "指派给", type: "combobox", options: userOptions(users, true), value: bug.assignedTo || "" },
          { key: "comment", label: "备注", type: "textarea" },
        ],
        onSubmit: async (values) => {
          await rpc("zentao/bug/confirm", { bugId: bug.id, assignedTo: values.assignedTo, comment: values.comment });
          showToast("Bug 已确认");
          loadBugs();
          openBug(bug.id);
        },
      });
    });
    row.appendChild(confirm);
  }
  return row;
}

async function openEditBug(bug, detail) {
  let options;
  try {
    options = await ensureBugOptions();
  } catch (error) {
    reportError(error);
    return;
  }
  const types = (options.types || []).filter((item) => item.value);
  const severities = (options.severities || []).filter((item) => item.value !== "");
  const priorities = (options.priorities || []).filter((item) => item.value !== "");
  const modules = (options.modules || []).filter((item) => item.value && item.value !== "0");
  const osOptions = (options.os || []).filter((item) => item.value !== "");
  const browsers = (options.browsers || []).filter((item) => item.value !== "");
  openModal({
    title: `编辑 Bug #${bug.id}`,
    submitLabel: "保存",
    onChange: (change) => {
      if (change.key === "type") syncOSByType(options, change.value);
    },
    fields: [
      { key: "title", label: "标题", required: true, value: bug.title },
      { key: "severity", label: "严重程度", type: "select", required: true, options: severities, value: String(bug.severity) },
      { key: "pri", label: "优先级", type: "select", required: true, options: priorities, value: String(bug.pri) },
      { key: "type", label: "类型", type: "combobox", required: true, options: types, value: bug.type },
      { key: "moduleId", label: "模块", type: "combobox", options: modules, value: String(bug.moduleId || "") },
      { key: "assignedTo", label: "指派给", type: "combobox", options: userOptions(detail.users || {}, true), value: bug.assignedTo || "" },
      { key: "os", label: "操作系统", type: "combobox", options: osOptions, value: bug.os || "" },
      { key: "browser", label: "浏览器", type: "combobox", options: browsers, value: bug.browser || "" },
      { key: "keywords", label: "关键词", value: bug.keywords || "" },
      { key: "steps", label: "复现步骤", type: "richtext", value: bug.steps || "" },
      { key: "comment", label: "修改备注", type: "textarea" },
    ],
    onSubmit: async (_values, changes) => {
      if (!Object.keys(changes).length) return;
      for (const key of ["severity", "pri", "moduleId"]) if (key in changes) changes[key] = Number(changes[key]);
      await rpc("zentao/bug/edit", { bugId: bug.id, ...changes });
      showToast("Bug 已保存");
      loadBugs();
      openBug(bug.id);
    },
  });
}

function taskActions(task) {
  const row = el("div", "actions-row");
  const make = (label, action, commentRequired, success) => {
    const button = el("button", null, label);
    button.type = "button";
    button.addEventListener("click", () => {
      openModal({
        title: `${label}测试单 #${task.id}`,
        submitLabel: label,
        fields: [{ key: "comment", label: commentRequired ? "原因（必填）" : "备注", type: "textarea", required: commentRequired }],
        onSubmit: async (values) => {
          await rpc(`zentao/testtask/${action}`, { taskId: task.id, comment: values.comment });
          showToast(success);
          loadTasks();
          openTask(task.id);
        },
      });
    });
    return button;
  };
  const start = () => make("开始", "start", false, "测试单已开始");
  const block = () => make("阻塞", "block", true, "测试单已阻塞");
  const close = () => make("关闭", "close", false, "测试单已关闭");
  const activate = () => make("激活", "activate", false, "测试单已激活");
  const edit = el("button", null, "编辑");
  edit.type = "button";
  edit.addEventListener("click", () => {
    rpc("zentao/testtask", { taskId: task.id })
      .then((detail) => openEditTestTask(task, detail))
      .catch((error) => reportError(error));
  });
  row.appendChild(edit);
  switch (task.status) {
    case "wait":
      row.append(start(), block(), close());
      break;
    case "doing":
      row.append(block(), close());
      break;
    case "blocked":
      row.append(close());
      break;
    case "done":
    case "closed":
      row.append(activate());
      break;
  }
  return row;
}

function stateReadOnly() {
  return state.readOnly === true;
}

function openDrawer(title, contentNode) {
  $("drawer-title").textContent = title;
  const content = $("drawer-content");
  content.textContent = "";
  content.appendChild(contentNode);
  $("drawer").classList.add("open");
  $("drawer").setAttribute("aria-hidden", "false");
}

function closeDrawer() {
  $("drawer").classList.remove("open");
  $("drawer").setAttribute("aria-hidden", "true");
}

async function openBug(bugId, action) {
  const token = ++seq.drawer;
  openDrawer(`Bug #${bugId}`, el("div", "loading", "加载中…"));
  try {
    const detail = await rpc("zentao/bug", { bugId });
    let typeLabel = detail.bug ? detail.bug.type : "";
    try {
      const options = await ensureBugOptions();
      const matched = (options.types || []).find((item) => item.value === (detail.bug || {}).type);
      if (matched) typeLabel = matched.label;
    } catch (error) {
      /* keep raw value */
    }
    if (token !== seq.drawer) return;
    renderBugDetail(detail, typeLabel);
    if (action) $("drawer-content").querySelector(`[data-action="${action}"]`)?.click();
  } catch (error) {
    if (token !== seq.drawer) return;
    openDrawer(`Bug #${bugId}`, el("div", "empty", ERROR_TEXT[error.kind] || "加载失败"));
    showBanner(error);
  }
}

function metaRow(term, value) {
  const wrapper = document.createElement("div");
  wrapper.appendChild(el("dt", null, term));
  wrapper.appendChild(el("dd", null, value === undefined || value === null || value === "" ? "-" : value));
  return wrapper;
}

function renderBugDetail(detail, typeLabel) {
  const bug = detail.bug || {};
  const container = document.createElement("div");
  $("drawer-title").textContent = `#${bug.id} ${bug.title || ""}`;

  const meta = el("dl", "meta");
  meta.append(
    metaRow("状态", BUG_STATUS[bug.status] || bug.status),
    metaRow("级别", SEVERITY[bug.severity] || bug.severity),
    metaRow("优先级", bug.pri),
    metaRow("类型", typeLabel || bug.type),
    metaRow("指派给", displayName(bug.assignedTo, detail.users)),
    metaRow("创建", `${displayName(bug.openedBy, detail.users)} · ${bug.openedDate || "-"}`),
    metaRow("解决", bug.resolution ? `${bug.resolution} · ${displayName(bug.resolvedBy, detail.users)}` : "-"),
    metaRow("模块", (detail.modulePath || []).map((node) => node.name).join(" / ") || "-"),
  );
  container.appendChild(meta);
  if (!stateReadOnly()) container.appendChild(bugActions(bug, detail.users || {}, { ...detail, typeLabel }));

  const steps = el("section", "section");
  steps.appendChild(el("h3", null, "复现步骤"));
  const prose = el("div", "prose");
  prose.innerHTML = sanitizeHtml(bug.steps || "");
  prepareLinks(prose);
  if (!prose.textContent.trim()) prose.textContent = "（无）";
  steps.appendChild(prose);
  container.appendChild(steps);

  const actions = detail.actions || [];
  if (actions.length) {
    const history = el("section", "section");
    history.appendChild(el("h3", null, `历史（${actions.length}）`));
    const list = el("ul", "history");
    for (const action of actions.slice().reverse()) {
      const item = document.createElement("li");
      item.appendChild(el("div", "who", `${action.actor || "-"} · ${action.date || ""}`));
      item.appendChild(el("div", "what", action.action || ""));
      if (action.comment) {
        const comment = el("div", "prose");
        comment.innerHTML = sanitizeHtml(action.comment);
        prepareLinks(comment);
        item.appendChild(comment);
      }
      list.appendChild(item);
    }
    history.appendChild(list);
    container.appendChild(history);
  }

  const content = $("drawer-content");
  content.textContent = "";
  content.appendChild(container);
}

async function openTask(taskId) {
  const token = ++seq.drawer;
  openDrawer(`测试单 #${taskId}`, el("div", "loading", "加载中…"));
  try {
    const detail = await rpc("zentao/testtask", { taskId });
    if (token !== seq.drawer) return;
    renderTaskDetail(detail);
  } catch (error) {
    if (token !== seq.drawer) return;
    openDrawer(`测试单 #${taskId}`, el("div", "empty", ERROR_TEXT[error.kind] || "加载失败"));
    showBanner(error);
  }
}

function renderTaskDetail(detail) {
  const task = detail.task || {};
  $("drawer-title").textContent = `#${task.id} ${task.name || ""}`;
  const container = document.createElement("div");

  const mailTo = (detail.mailto || "")
    .split(",")
    .map((account) => account.trim())
    .filter(Boolean)
    .map((account) => displayName(account, detail.users))
    .join("、");

  const meta = el("dl", "meta");
  meta.append(
    metaRow("当前状态", TASK_STATUS[task.status] || task.status),
    metaRow("优先级", task.pri ? task.pri : "-"),
    metaRow("负责人", displayName(task.owner, detail.users)),
    metaRow("抄送给", mailTo),
    metaRow("所属迭代", task.projectName || task.projectId),
    metaRow("版本", task.buildName || task.buildId),
    metaRow("开始", task.begin),
    metaRow("结束", task.end),
  );
  container.appendChild(meta);
  if (!stateReadOnly()) container.appendChild(taskActions(task));

  const descSection = el("section", "section");
  descSection.appendChild(el("h3", null, "版本描述"));
  const desc = el("div", "prose");
  desc.innerHTML = sanitizeHtml(detail.desc || "");
  prepareLinks(desc);
  if (!desc.textContent.trim()) desc.textContent = "（无）";
  descSection.appendChild(desc);
  container.appendChild(descSection);

  const grid = el("div", "grid-2 section");

  const stories = el("div", "card");
  stories.appendChild(el("h4", null, `关联需求（${(detail.stories || []).length}）`));
  const storyList = document.createElement("ul");
  for (const story of detail.stories || []) {
    storyList.appendChild(el("li", null, `#${story.id} ${story.title}`));
  }
  stories.appendChild(storyList);
  if (!(detail.stories || []).length) stories.appendChild(el("div", "empty", "无"));

  const bugs = el("div", "card");
  bugs.appendChild(el("h4", null, `关联 Bug（${(detail.bugs || []).length}）`));
  const bugList = document.createElement("ul");
  for (const bug of detail.bugs || []) {
    bugList.appendChild(el("li", null, `#${bug.id} ${bug.title}`));
  }
  bugs.appendChild(bugList);
  if (!(detail.bugs || []).length) bugs.appendChild(el("div", "empty", "无"));

  grid.append(stories, bugs);
  container.appendChild(grid);

  const casesSection = el("section", "section");
  casesSection.appendChild(el("h3", null, "用例执行"));
  const cases = el("div", "empty", "加载中…");
  casesSection.appendChild(cases);
  container.appendChild(casesSection);

  const content = $("drawer-content");
  content.textContent = "";
  content.appendChild(container);

  rpc("zentao/testtask/cases", { taskId: task.id, page: 1, pageSize: 100 })
    .then((result) => {
      const items = result.items || [];
      cases.textContent = "";
      if (!items.length) {
        cases.textContent = "该测试单未关联用例";
        return;
      }
      const table = document.createElement("table");
      const head = document.createElement("thead");
      const headRow = document.createElement("tr");
      ["ID", "用例", "执行人", "结果", "时间"].forEach((label) => headRow.appendChild(el("th", null, label)));
      head.appendChild(headRow);
      table.appendChild(head);
      const body = document.createElement("tbody");
      for (const run of items) {
        const row = document.createElement("tr");
        row.appendChild(el("td", "id", `#${run.id}`));
        row.appendChild(el("td", null, run.title || `用例 #${run.caseId}`));
        row.appendChild(el("td", null, displayName(run.assignedTo, detail.users)));
        row.appendChild(el("td", null, run.result || run.status || "-"));
        row.appendChild(el("td", "when", run.openedDate || "-"));
        body.appendChild(row);
      }
      table.appendChild(body);
      cases.appendChild(table);
    })
    .catch((error) => {
      cases.textContent = ERROR_TEXT[error.kind] || "用例加载失败";
    });
}

function renderStoryTabs() {
  const tabs = $("story-tabs");
  tabs.textContent = "";
  for (const [value, label] of STORY_TABS) {
    const button = el("button", value === state.story.browseType ? "active" : "", label);
    button.type = "button";
    button.addEventListener("click", () => {
      if (state.story.browseType === value) return;
      state.story.browseType = value;
      state.story.moduleId = 0;
      state.story.page = 1;
      state.story.total = 0;
      if (state.storyModuleCombo) state.storyModuleCombo._setValue("0");
      renderStoryTabs();
      loadStories();
    });
    tabs.appendChild(button);
  }
}

async function ensureProjects() {
  if (!state.projects.length) {
    try {
      state.projects = (await rpc("zentao/projects")) || [];
    } catch (error) {
      state.projects = [];
    }
    if (state.storyProjectCombo) {
      const options = [{ value: "0", label: "请选择迭代" }];
      for (const project of state.projects) {
        options.push({ value: String(project.id), label: `${project.name}（#${project.id}）` });
      }
      state.storyProjectCombo._setOptions(options, String(state.story.projectId || 0));
    }
  }
}

async function loadStoryModules() {
  try {
    state.storyModules = (await rpc("zentao/story/modules", { productId: state.productId })) || [];
  } catch (error) {
    state.storyModules = [];
  }
  if (!state.storyModuleCombo) return;
  const options = [{ value: "0", label: "全部模块" }];
  for (const module of state.storyModules) {
    const depth = (module.path || "").split("/").filter(Boolean).length - 1;
    options.push({ value: String(module.id), label: `${"　".repeat(Math.max(0, depth))}${module.name}` });
  }
  state.storyModuleCombo._setOptions(options, String(state.story.moduleId || 0));
}

async function loadStories() {
  const token = ++seq.stories;
  const loading = $("stories-loading");
  const table = $("story-table");
  const empty = $("stories-empty");
  loading.hidden = false;
  table.hidden = true;
  empty.hidden = true;
  try {
    const byProject = state.story.scope === "project" && state.story.projectId > 0;
    const result = byProject
      ? await rpc("zentao/project/stories", {
          projectId: state.story.projectId,
          moduleId: state.story.moduleId,
          page: state.story.page,
          pageSize: state.story.pageSize,
          recTotal: state.story.total,
        })
      : await rpc("zentao/stories", {
          productId: state.productId,
          browseType: state.story.browseType,
          moduleId: state.story.moduleId,
          page: state.story.page,
          pageSize: state.story.pageSize,
          recTotal: state.story.total,
        });
    if (token !== seq.stories) return;
    state.story.total = result.total || 0;
    state.story.pageTotal = result.pageTotal || 1;
    state.storyUsers = result.users || {};
    hideBanner();
    renderStories(result.items || []);
  } catch (error) {
    if (token !== seq.stories) return;
    renderStories([]);
    reportError(error);
  } finally {
    if (token === seq.stories) loading.hidden = true;
  }
}

function renderStories(items) {
  const rows = $("story-rows");
  const table = $("story-table");
  const empty = $("stories-empty");
  rows.textContent = "";
  if (!items.length) {
    table.hidden = true;
    empty.hidden = false;
    renderPager("story-pager", state.story, loadStories);
    return;
  }
  for (const story of items) {
    const row = document.createElement("tr");
    row.appendChild(el("td", "id", `#${story.id}`));
    row.appendChild(el("td", "title", story.title));
    const status = el("td");
    status.appendChild(el("span", "badge " + (story.status || ""), STORY_STATUS[story.status] || story.status || "-"));
    row.appendChild(status);
    row.appendChild(el("td", null, STORY_STAGE[story.stage] || story.stage || "-"));
    row.appendChild(el("td", null, story.pri ? story.pri : "-"));
    row.appendChild(el("td", null, story.estimate ? story.estimate : "-"));
    row.appendChild(el("td", null, story.taskCount ? story.taskCount : "-"));
    row.appendChild(el("td", null, story.bugCount ? story.bugCount : "-"));
    row.appendChild(el("td", null, displayName(story.assignedTo, state.storyUsers)));
    row.appendChild(el("td", "when", (story.openedDate || "").slice(0, 16)));
    row.addEventListener("click", () => openStory(story.id));
    rows.appendChild(row);
  }
  table.hidden = false;
  empty.hidden = true;
  renderPager("story-pager", state.story, loadStories);
}

async function openStory(storyId) {
  const token = ++seq.drawer;
  openDrawer(`需求 #${storyId}`, el("div", "loading", "加载中…"));
  try {
    const detail = await rpc("zentao/story", { storyId });
    if (token !== seq.drawer) return;
    renderStoryDetail(detail);
  } catch (error) {
    if (token !== seq.drawer) return;
    openDrawer(`需求 #${storyId}`, el("div", "empty", ERROR_TEXT[error.kind] || "加载失败"));
    reportError(error);
  }
}

function renderStoryDetail(detail) {
  const story = detail.story || {};
  $("drawer-title").textContent = `#${story.id} ${story.title || ""}`;
  const container = document.createElement("div");

  const meta = el("dl", "meta");
  meta.append(
    metaRow("状态", STORY_STATUS[story.status] || story.status),
    metaRow("阶段", STORY_STAGE[story.stage] || story.stage),
    metaRow("优先级", story.pri ? story.pri : "-"),
    metaRow("预计工时", story.estimate ? story.estimate : "-"),
    metaRow("所属计划", story.planTitle || (story.planId ? String(story.planId) : "-")),
    metaRow("创建", `${displayName(story.openedBy, detail.users)} · ${(story.openedDate || "").slice(0, 16)}`),
    metaRow("指派给", displayName(story.assignedTo, detail.users)),
    metaRow("模块", (detail.modulePath || []).map((node) => node.name).join(" / ") || "-"),
  );
  container.appendChild(meta);

  for (const [title, html] of [["需求描述", story.spec], ["验收标准", story.verify]]) {
    const section = el("section", "section");
    section.appendChild(el("h3", null, title));
    const prose = el("div", "prose");
    prose.innerHTML = sanitizeHtml(html || "");
    prepareLinks(prose);
    if (!prose.textContent.trim()) prose.textContent = "（无）";
    section.appendChild(prose);
    container.appendChild(section);
  }

  const bugs = detail.bugs || [];
  const bugsSection = el("section", "section");
  bugsSection.appendChild(el("h3", null, `关联 Bug（${bugs.length}）`));
  if (bugs.length) {
    const list = el("ul", "history");
    for (const bug of bugs) {
      const item = document.createElement("li");
      const link = el("a", null, `#${bug.id} ${bug.title}`);
      link.href = "###";
      link.addEventListener("click", (event) => {
        event.preventDefault();
        openBug(bug.id);
      });
      item.appendChild(link);
      list.appendChild(item);
    }
    bugsSection.appendChild(list);
  } else {
    bugsSection.appendChild(el("div", "empty", "无"));
  }
  container.appendChild(bugsSection);

  const actions = detail.actions || [];
  if (actions.length) {
    const history = el("section", "section");
    history.appendChild(el("h3", null, `历史（${actions.length}）`));
    const list = el("ul", "history");
    for (const action of actions.slice().reverse()) {
      const item = document.createElement("li");
      item.appendChild(el("div", "who", `${displayName(action.actor, detail.users)} · ${action.date || ""}`));
      item.appendChild(el("div", "what", action.action || ""));
      list.appendChild(item);
    }
    history.appendChild(list);
    container.appendChild(history);
  }

  const content = $("drawer-content");
  content.textContent = "";
  content.appendChild(container);
}

function switchView(view) {
  state.view = view;
  for (const button of document.querySelectorAll(".side button")) {
    button.classList.toggle("active", button.dataset.view === view);
  }
  $("bugs-view").hidden = view !== "bugs";
  $("testtasks-view").hidden = view !== "testtasks";
  $("stories-view").hidden = view !== "stories";
  $("builds-view").hidden = view !== "builds";
  const titles = { bugs: "禅道 Pro · Bug", testtasks: "禅道 Pro · 测试单", stories: "禅道 Pro · 需求", builds: "禅道 Pro · 版本" };
  if (host && typeof host.setTitle === "function") host.setTitle(titles[view] || "禅道 Pro");
  if (view === "bugs") loadBugs();
  else if (view === "testtasks") loadTasks();
  else if (view === "builds") showBuilds();
  else {
    if (!state.storyModules.length) loadStoryModules();
    loadStories();
  }
}

function bindUi() {
  renderBugTabs();
  $("product").addEventListener("change", (event) => {
    state.productId = Number(event.target.value) || 0;
    state.bugOptions = null;
    state.testOptions = null;
    state.buildProjectId = 0;
    state.storyModules = [];
    state.story.moduleId = state.story.total = state.story.projectId = 0;
    state.story.page = 1;
    state.storyProjectCombo?._setValue("0");
    seq.builds++;
    state.users = {};
    state.bug.page = 1;
    state.bug.total = 0;
    state.bug.moduleId = 0;
    state.task.page = 1;
    state.task.total = 0;
    storageSet("zentao.product", state.productId);
    hideBanner();
    loadModules();
    loadBugs();
    loadTasks();
    if (state.view === "builds") showBuilds();
    if (state.view === "stories") {
      loadStoryModules();
      loadStories();
    }
  });
  state.buildProjectCombo = mountCombo("build-project-box", {
    placeholder: "选择迭代，可输入名称或 ID",
    onSelect(value) { state.buildProjectId = Number(value) || 0; showBuilds(); },
  });
  $("build-create").addEventListener("click", () => openBuildCreate().catch(reportError));
  $("story-create").addEventListener("click", () => openStoryCreate().catch(reportError));
  state.moduleCombo = mountCombo("module-box", {
    placeholder: "全部模块",
    onSelect: (value) => {
      if (state.search.active) clearSearch();
      state.bug.moduleId = Number(value) || 0;
      state.bug.page = 1;
      state.bug.total = 0;
      loadBugs();
    },
  });
  renderStoryTabs();
  state.storyModuleCombo = mountCombo("story-module-box", {
    placeholder: "全部模块",
    onSelect: (value) => {
      state.story.moduleId = Number(value) || 0;
      state.story.page = 1;
      state.story.total = 0;
      loadStories();
    },
  });
  state.storyProjectCombo = mountCombo("story-project-box", {
    placeholder: "请选择迭代（可输入筛选）",
    onSelect: (value) => {
      state.story.projectId = Number(value) || 0;
      state.story.page = 1;
      state.story.total = 0;
      if (state.story.projectId) loadStories();
    },
  });
  $("story-scope").addEventListener("change", async (event) => {
    state.story.scope = event.target.value;
    state.story.page = 1;
    state.story.total = 0;
    if (state.story.scope === "project") {
      await ensureProjects();
      $("story-project-box").hidden = false;
      if (!state.story.projectId) return; // wait for the user to pick an iteration
    } else {
      $("story-project-box").hidden = true;
    }
    loadStories();
  });
  $("task-status").value = state.task.status;
  $("task-status").addEventListener("change", (event) => {
    state.task.status = event.target.value;
    state.task.page = 1;
    state.task.total = 0;
    loadTasks();
  });
  bindPermissions();
  $("refresh").addEventListener("click", () => {
    hideBanner();
    if (state.view === "bugs") loadBugs();
    else if (state.view === "testtasks") loadTasks();
    else if (state.view === "builds") showBuilds();
    else loadStories();
  });
  $("banner-close").addEventListener("click", hideBanner);
  // 富文本里的链接自己接管：宿主要么不管、要么把工作台导航掉，都不能直接放行。
  document.addEventListener("click", interceptLinks, true);
  $("bug-confirm-mine").addEventListener("click", () => bulkMyBugs("confirm"));
  $("bug-resolve-mine").addEventListener("click", () => bulkMyBugs("resolve"));
  $("bug-create").addEventListener("click", openCreateBug);
  $("bug-search-btn").addEventListener("click", () => runSearch(1));
  $("bug-clear-search").addEventListener("click", clearSearch);
  $("bug-export").addEventListener("click", exportBugs);
  $("bug-search").addEventListener("keydown", (event) => {
    if (event.key === "Enter") {
      event.preventDefault();
      runSearch(1);
    }
  });
  $("task-create").addEventListener("click", openCreateTestTask);
  $("modal-form").addEventListener("submit", submitModal);
  $("modal-body").addEventListener("combochange", (event) => {
    if (modalOnChange) modalOnChange(event.detail);
  });
  $("modal-close").addEventListener("click", dismissModal);
  $("modal-cancel").addEventListener("click", dismissModal);
  $("modal").addEventListener("click", (event) => {
    if (event.target === $("modal")) dismissModal();
  });
  $("drawer-close").addEventListener("click", closeDrawer);
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && !$("permissions").open) {
      if (!$("modal").hidden) dismissModal();
      else closeDrawer();
    }
  });
  for (const button of document.querySelectorAll(".side button")) {
    button.addEventListener("click", () => switchView(button.dataset.view));
  }
}

async function main() {
  if (!host) {
    showBanner("这个页面需要在 DBX 插件工作台中打开。", "info");
    return;
  }
  await host.ready;
  state.connectionId = connectionIdOf(host.context);
  if (typeof host.onContext === "function") {
    host.onContext((next) => {
      const nextId = connectionIdOf(next);
      if (nextId && nextId !== state.connectionId) {
        if ($("permissions").open) $("permissions").close();
        closeModal();
        closeDrawer();
        state.readOnly = true;
        state.projects = [];
        state.bugOptions = state.testOptions = null;
        state.buildProjectId = state.story.projectId = 0;
        state.storyModules = [];
        state.user = null;
        seq.builds++;
        state.connectionId = nextId;
        boot().then(() => switchView(state.view));
      }
    });
  }
  applyTheme();
  bindUi();
  if (!state.connectionId) {
    showBanner("请从禅道连接打开此工作台。", "info");
    return;
  }
  await boot();
}

main();
