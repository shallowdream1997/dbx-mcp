"use strict";
const $ = (id) => document.getElementById(id);
const host = window.dbxPlugin;
const state = {
  id: "",
  name: "",
  readOnly: true,
  base: "",
  groups: [],
  projects: [],
  group: null,
  project: null,
  catalog: null,
};
let session = 0,
  sequence = 0,
  navEpoch = 0,
  current,
  toastTimer;
const initialFilter = () => ({ category: 0, keyword: "", tag: "", status: "", page: 1, limit: 20 });
let filter = initialFilter();
const el = (tag, cls, value) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (value != null) e.textContent = value;
  return e;
};
function button(label, click, cls) {
  const b = el("button", cls, label);
  b.type = "button";
  b.onclick = click;
  return b;
}
function message(id, text = "") {
  $(id).textContent = text;
  $(id).hidden = !text;
}
const errorText = (e) => e?.detail || e?.message || String(e);
function toast(text) {
  clearTimeout(toastTimer);
  message("toast", text);
  toastTimer = setTimeout(() => message("toast"), 3500);
}
function timestamp(v) {
  const n = Number(v);
  if (!n) return "—";
  const d = new Date(n < 1e12 ? n * 1000 : n);
  return Number.isFinite(d.getTime()) ? d.toLocaleString("sv-SE") : "—";
}
function setReadOnly(value) {
  state.readOnly = value;
  $("read-only").hidden = !value;
}
function rpc(method, params = {}) {
  if (!state.id) throw Error("请从 DBX 的 YApi 连接打开工作台");
  return host.invoke(method, { ...params, connectionId: state.id }, { timeoutMs: 90000 });
}
function api(name, args = {}) {
  return rpc("yapi/" + name, args);
}
function choice(label, items, value = "") {
  const s = el("select");
  s.setAttribute("aria-label", label);
  for (const [v, title] of items) s.add(new Option(title, String(v)));
  s.value = String(value);
  return s;
}
function searchBox(placeholder, value = "") {
  const input = el("input");
  input.type = "search";
  input.placeholder = placeholder;
  input.value = value;
  input.setAttribute("aria-label", placeholder);
  return input;
}
const empty = (text) => el("div", "y-empty", text);
function plain(html) {
  const template = el("template");
  template.innerHTML = String(html || "");
  return template.content.textContent.trim();
}
async function openNative(path) {
  if (!path.startsWith("/") || path.startsWith("//")) return;
  const url = state.base + path;
  try {
    if (!url.startsWith("https://sre-yapi.ux168.cn/") || !host.openUrl) throw Error();
    const res = await host.openUrl(url);
    if (res === false || res?.success === false) throw Error();
  } catch {
    message("banner", "请在 YApi 打开 " + url);
  }
}
function showTabs(view) {
  const p = state.project;
  const tabs = p
    ? [
        ["interfaces", "接口列表"],
        ["categories", "接口分类"],
        ["wiki", "项目 Wiki"],
        ["activity", "动态"],
        ["members", "成员管理"],
        ["settings", "设置"],
      ]
    : [
        ["projects", "项目列表"],
        ["members", "成员列表"],
        ["activity", "分组动态"],
        ["settings", "分组设置"],
      ];
  $("tabs").replaceChildren();
  for (const [name, label] of tabs) {
    const b = button(label, () => go({ tab: name }));
    if (p && state.catalog && ["interfaces", "categories"].includes(name))
      b.append(
        el("span", "tab-count", name === "interfaces" ? state.catalog.list.length : state.catalog.categories.length),
      );
    b.setAttribute("aria-current", name === (view.tab === "detail" ? "interfaces" : view.tab) ? "page" : "false");
    $("tabs").append(b);
  }
  const path = p
    ? "/project/" +
      p._id +
      ({
        members: "/members",
        activity: "/activity",
        wiki: "/wiki",
        settings: "/setting",
        detail: "/interface/api/" + (view.id || ""),
      }[view.tab] || "/interface/api")
    : "/group/" + state.group._id;
  $("native").hidden = false;
  $("native").onclick = () => openNative(path);
}
function selectors() {
  const gs = $("group"),
    ps = $("project");
  gs.replaceChildren(...state.groups.map((g) => new Option(g.name, g._id)));
  gs.value = String(state.group?._id || "");
  gs.disabled = !state.groups.length;
  const projects = state.projects.slice();
  if (state.project && !projects.some((p) => p._id === state.project._id)) projects.unshift(state.project);
  ps.replaceChildren(new Option("全部项目", ""), ...projects.map((p) => new Option(p.name, p._id)));
  ps.value = state.project ? String(state.project._id) : "";
  ps.disabled = !state.group;
  for (const s of [gs, ps]) s.title = s.selectedOptions[0]?.text || "";
}
function jump(text) {
  let target = text.trim();
  if (/^\d+$/.test(target)) target = "/project/" + target;
  if (/^https?:/i.test(target)) {
    const u = new URL(target),
      base = new URL(state.base);
    if (
      u.origin !== base.origin ||
      u.username ||
      u.password ||
      !u.pathname.startsWith(base.pathname.replace(/\/$/, "") + "/")
    )
      throw Error("请粘贴当前 YApi 站点的链接");
    target = u.pathname.slice(base.pathname.replace(/\/$/, "").length);
  }
  const g = target.match(/^\/group\/([1-9]\d*)\/?$/);
  if (g) return { gid: Number(g[1]), tab: "projects" };
  const m = target.match(
    /^\/project\/([1-9]\d*)(?:\/(?:(interface\/api)(?:\/(cat_)?([1-9]\d*))?|(members|setting|wiki|activity)))?\/?$/,
  );
  if (!m || !Number.isSafeInteger(Number(m[1]))) throw Error("请输入有效的项目 ID、分组链接、项目链接或接口链接");
  return {
    pid: Number(m[1]),
    tab: m[4] && !m[3] ? "detail" : m[5] === "setting" ? "settings" : m[5] || "interfaces",
    id: !m[3] && m[4] ? Number(m[4]) : null,
    cat: m[3] ? Number(m[4]) : 0,
  };
}
function reload() {
  if (!state.group) return bind(host.context, true);
  const route = current?.route || { tab: state.project ? "interfaces" : "projects" };
  return go({ ...route, edit: false, force: true });
}
async function refreshNames(ctx) {
  const groupData = await ctx.api("list_groups");
  const projects = await ctx.api("list_projects", { group_id: ctx.group._id });
  if (current !== ctx) return;
  state.groups = groupData.groups;
  state.projects = projects.projects;
  state.group = ctx.group = state.groups.find((g) => g._id === ctx.group._id) || ctx.group;
  if (ctx.project) {
    Object.assign(ctx.project, state.projects.find((p) => p._id === ctx.project._id) || {});
    state.catalog = null;
  }
  selectors();
  showTabs(ctx.route);
}
async function go(route, skipGuard = false) {
  const prev = current;
  selectors();
  if (!skipGuard && prev?.canLeave && !(await prev.canLeave())) return;
  if (current !== prev) return;
  const serial = ++navEpoch,
    key = session;
  sequence = serial;
  const active = () => key === session && sequence === serial;
  message("banner");
  message("toast");
  $("view").setAttribute("aria-busy", "true");
  $("view").inert = true;
  if (!prev) $("view").replaceChildren(empty("正在读取 YApi…"));
  let mounted = false;
  try {
    const old = state.project;
    const pid = route.gid ? 0 : (route.pid ?? old?._id ?? 0);
    let group = state.group,
      project = old,
      groups = state.groups,
      projects = state.projects,
      catalog = state.catalog;
    const reset = pid !== (old?._id || 0);
    if (route.force) {
      const data = await api("list_groups");
      if (!active()) return;
      groups = data.groups;
      setReadOnly(data.read_only !== false);
    }
    if (pid) {
      if (reset || route.force || !catalog) {
        const data = await api("interface_catalog", { project_id: pid });
        if (!active()) return;
        if (data?.project?._id !== pid || !Array.isArray(data.list) || !Array.isArray(data.categories))
          throw Error("项目接口目录不完整");
        project = { ...data.project };
        group = groups.find((g) => g._id === project.group_id);
        if (!group) throw Error("项目所属分组不可见");
        catalog = data;
      }
    } else {
      project = null;
      catalog = null;
      group = groups.find((g) => g._id === (route.gid || group?._id));
    }
    if (!group) throw Error("未找到可访问的 YApi 分组");
    if (route.force || !project || state.group?._id !== group._id) {
      const data = await api("list_projects", { group_id: group._id });
      if (!active()) return;
      projects = data.projects;
    }
    if (route.cat && !catalog?.categories.some((c) => c._id === route.cat)) throw Error("分类不属于当前项目");
    Object.assign(state, { group, project, catalog, groups, projects });
    if (reset) filter = initialFilter();
    if (route.cat !== undefined || (filter.category && !catalog?.categories.some((c) => c._id === filter.category)))
      filter = { ...initialFilter(), category: route.cat || 0 };
    if (document.activeElement !== $("jump-target")) $("jump").reset();
    selectors();
    showTabs(route);
    const root = el("div", "page-root");
    const ctx = {
      serial,
      root,
      project,
      group,
      categories: catalog?.categories || [],
      id: route.id || null,
      catid: filter.category || null,
      edit: route.edit,
      readOnly: state.readOnly || (!!project && !!project.role && !["owner", "admin", "dev"].includes(project.role)),
      baseUrl: state.base,
      route: { tab: route.tab, id: route.id, edit: route.edit },
      api: async (name, args) => {
        if (!active()) throw Error("页面已切换");
        const data = await api(name, args);
        if (!active()) throw Error("页面已切换");
        return data;
      },
      notify: (text) => {
        if (active()) toast(text);
      },
      back: () => {
        if (active()) return go({ tab: "interfaces" });
      },
      saved: async (id) => {
        if (!active()) return;
        await go({ tab: "detail", id: Number(id), force: true }, true);
        if (key === session && current?.id === Number(id)) toast("已保存到 YApi");
      },
      refresh: () => active() && refreshNames(ctx),
      openNative: (path) => active() && openNative(path),
    };
    current = ctx;
    mounted = true;
    $("view").replaceChildren(root);
    switch (route.tab) {
      case "projects":
        return projectList(ctx);
      case "categories":
        return categoriesPage(ctx);
      case "interfaces":
        return interfaceList(ctx);
      case "detail":
        return await window.YApiDocument.open(ctx);
      case "wiki":
        return await window.YApiDocument.wiki(ctx);
      case "members":
      case "settings":
        ctx.readOnly = state.readOnly;
        return await window.YApiAdmin[route.tab](ctx);
      case "activity":
        return await activity(ctx);
    }
  } catch (e) {
    if (!active()) return;
    if (!mounted && prev) {
      sequence = prev.serial;
      message("banner", errorText(e));
      selectors();
      $("view").inert = false;
      $("view").removeAttribute("aria-busy");
      return;
    }
    const node = empty(errorText(e));
    node.append(button("重新加载", () => go(route, true)));
    $("view").replaceChildren(node);
  } finally {
    if (active()) {
      $("view").inert = false;
      $("view").removeAttribute("aria-busy");
    }
  }
}

function toolbar(...children) {
  const row = el("div", "y-toolbar");
  row.append(...children);
  return row;
}
const spacer = () => el("div", "spacer");
function title(text, count) {
  const h = el("h2", "y-title", text);
  if (count != null) h.append(el("span", "y-count", count));
  return h;
}
function projectList(ctx) {
  const q = searchBox("搜索项目名称或 ID"),
    list = el("section", "y-scroll");
  const group = state.group;
  const name = title(group.name, state.projects.length);
  ctx.root.append(
    toolbar(
      name,
      spacer(),
      q,
      button("重置", () => {
        q.value = "";
        paint();
      }),
    ),
    list,
  );
  if (group.desc) name.title = plain(group.desc);
  function paint() {
    const needle = q.value.trim().toLowerCase();
    const rows = state.projects
      .filter((p) => (p.name + " " + p._id).toLowerCase().includes(needle))
      .sort((a, b) => (b.up_time || 0) - (a.up_time || 0));
    list.replaceChildren();
    if (!rows.length) {
      list.append(empty(needle ? "没有匹配的项目" : "当前分组暂无项目"));
      return;
    }
    const privateGroup = group.type === "private";
    for (const follow of privateGroup ? [false, true] : [false]) {
      const items = rows.filter((r) => !privateGroup || !!r.follow === follow);
      if (!items.length) continue;
      if (privateGroup) list.append(title(follow ? "我的关注" : "我的项目", items.length));
      const grid = el("div", "y-projects");
      for (const p of items) {
        const card = button("", () => go({ tab: "interfaces", pid: p._id }), "y-card");
        const info = el("div", "y-card-main");
        const h = el("strong", "", p.name || "项目 " + p._id);
        const emblem = el("span", "y-emblem", Array.from(p.name || "Y")[0].toUpperCase());
        emblem.dataset.tone = String(p._id % 5);
        const meta = el("div", "y-meta");
        meta.append(el("span", "", "#" + p._id));
        if (p.project_type) meta.append(el("span", "", p.project_type === "private" ? "私有" : "公开"));
        if (p.follow) meta.append(el("span", "y-star", "★ 已关注"));
        if (p.up_time) meta.append(el("time", "", timestamp(p.up_time)));
        info.append(h, meta);
        if (p.desc) info.append(el("p", "y-desc", plain(p.desc)));
        card.append(emblem, info, el("span", "y-arrow", "›"));
        grid.append(card);
      }
      list.append(grid);
    }
  }
  q.oninput = paint;
  paint();
}

function dataTable(headers) {
  const wrap = el("div", "y-table-wrap"),
    table = el("table", "y-table"),
    tr = table.createTHead().insertRow();
  for (const label of headers) tr.append(el("th", "", label));
  const body = table.createTBody();
  wrap.append(table);
  return { wrap, body };
}
function cell(row, value, cls = "") {
  const td = row.insertCell();
  if (value instanceof Node) td.append(value);
  else td.textContent = value ?? "—";
  td.className = cls;
  return td;
}
function writeBtn(ctx, label, action, cls = "") {
  const b = button(label, action, cls);
  if (ctx.readOnly) {
    b.disabled = true;
    b.title = "此连接为只读或当前角色无编辑权限";
  }
  return b;
}
function categoriesPage(ctx) {
  const q = searchBox("搜索分类名称或简介");
  const { wrap, body } = dataTable(["分类名称", "分类简介", "接口数量", "操作"]);
  ctx.root.append(
    toolbar(
      q,
      button("重置", () => {
        q.value = "";
        paint();
      }),
      spacer(),
      writeBtn(ctx, "＋ 添加分类", () => categoryDialog(ctx), "primary"),
    ),
    wrap,
  );
  function paint() {
    const needle = q.value.trim().toLowerCase();
    body.replaceChildren();
    for (const cat of ctx.categories) {
      if (!(cat.name + " " + (cat.desc || "")).toLowerCase().includes(needle)) continue;
      const tr = body.insertRow();
      const select = () => go({ tab: "interfaces", cat: cat._id });
      cell(tr, button(cat.name, select, "link"), "y-name");
      cell(tr, plain(cat.desc) || "—", "y-desc-col");
      cell(tr, button(String(cat.count), select, "link"));
      const actions = cell(tr, "", "y-ops");
      const edit = writeBtn(ctx, "编辑分类", () => categoryDialog(ctx, cat));
      if (!cat.revision) {
        edit.disabled = true;
        edit.title = "请刷新后再编辑分类";
      }
      actions.append(
        edit,
        writeBtn(ctx, "添加接口", () => go({ tab: "detail", cat: cat._id, edit: true })),
      );
    }
    if (!body.rows.length) cell(body.insertRow(), "暂无匹配的分类", "y-empty").colSpan = 4;
  }
  q.oninput = paint;
  paint();
}
function categoryDialog(ctx, category) {
  const dialog = $("category-dialog"),
    f = $("category-form");
  message("category-error");
  $("category-title").textContent = category ? "编辑分类" : "添加分类";
  f.elements.namedItem("name").value = category?.name || "";
  f.elements.desc.value = category?.desc || "";
  $("category-cancel").onclick = () => dialog.close();
  dialog.oncancel = (event) => {
    if (dialog.inert) event.preventDefault();
  };
  dialog.inert = false;
  f.onsubmit = async (event) => {
    event.preventDefault();
    if (dialog.inert || ctx !== current) return;
    const name = f.elements.namedItem("name").value.trim();
    if (!name) return message("category-error", "请填写分类名称");
    if (ctx.categories.some((c) => c._id !== category?._id && c.name === name))
      return message("category-error", "项目内已有同名分类");
    dialog.inert = true;
    const args = { project_id: ctx.project._id, name, desc: f.elements.desc.value };
    if (category) Object.assign(args, { catid: category._id, expected_revision: category.revision });
    try {
      await ctx.api(category ? "update_category" : "create_category", args);
      dialog.close();
      await go({ tab: ctx.route.tab, force: true }, true);
      toast("分类已保存");
    } catch (e) {
      if (ctx === current) message("category-error", errorText(e));
    } finally {
      if (ctx === current || !dialog.open) dialog.inert = false;
    }
  };
  dialog.showModal();
  f.elements.namedItem("name").focus();
}
function interfaceList(ctx) {
  const rows = state.catalog.list;
  const byID = new Map(ctx.categories.map((c) => [c._id, c]));
  const tags = [...new Set(rows.flatMap((r) => r.tag || []).filter(Boolean))].sort();
  if (!tags.includes(filter.tag)) filter.tag = "";
  const cat = choice(
    "接口分类",
    [[0, "全部分类 (" + rows.length + ")"], ...ctx.categories.map((c) => [c._id, c.name + " (" + c.count + ")"])],
    filter.category,
  );
  const status = choice(
    "接口状态",
    [
      ["", "全部状态"],
      ["done", "已完成"],
      ["undone", "未完成"],
    ],
    filter.status,
  );
  const tag = choice("Tag", [["", "全部 Tag"], ...tags.map((t) => [t, t])], filter.tag);
  const q = searchBox("搜索接口名称、路径、方法或 ID", filter.keyword);
  const reset = button("重置", () => {
    q.value = "";
    cat.value = "0";
    tag.value = status.value = "";
    apply();
  });
  const left = toolbar(
    cat,
    status,
    tag,
    q,
    button("查询", () => apply(), "y-search"),
    reset,
    spacer(),
    writeBtn(ctx, "添加分类", () => categoryDialog(ctx)),
    writeBtn(ctx, "＋ 添加接口", () => go({ tab: "detail", edit: true }), "primary"),
  );
  const detail = el("div", "y-category-info");
  const { wrap, body } = dataTable([
    "接口名称",
    "接口路径",
    "开放接口",
    "接口分类",
    "状态",
    "Tag",
    "更新时间",
    "操作",
  ]);
  const pager = el("footer", "y-pager");
  ctx.root.append(left, detail, wrap, pager);
  const total = el("span");
  const size = choice(
    "每页条数",
    [20, 50, 100, 200].map((n) => [n, n + " 条 / 页"]),
    filter.limit,
  );
  const prev = button("上一页", () => {
      filter.page--;
      paint();
    }),
    next = button("下一页", () => {
      filter.page++;
      paint();
    }),
    info = el("span");
  pager.append(total, size, spacer(), prev, info, next);
  function apply() {
    Object.assign(filter, {
      keyword: q.value.trim(),
      tag: tag.value,
      status: status.value,
      category: Number(cat.value),
      page: 1,
      limit: Number(size.value),
    });
    paint();
  }
  for (const select of [cat, status, tag, size]) select.onchange = apply;
  q.oninput = (e) => {
    if (!e.isComposing) apply();
  };
  q.oncompositionend = apply;
  q.onkeydown = (e) => {
    if (e.key === "Enter" && !e.isComposing) apply();
  };
  function paint() {
    const category = byID.get(filter.category);
    detail.replaceChildren();
    detail.hidden = !category;
    if (category) {
      detail.append(el("strong", "", category.name), el("span", "", plain(category.desc)));
      if (category.revision)
        detail.append(
          spacer(),
          writeBtn(ctx, "编辑分类", () => categoryDialog(ctx, category), "link"),
        );
    }
    const needle = filter.keyword.toLowerCase();
    const list = rows.filter(
      (r) =>
        (!category || r.catid === category._id) &&
        (!filter.status || r.status === filter.status) &&
        (!filter.tag || r.tag?.includes(filter.tag)) &&
        [r.title, r.path, r.method, r._id].some((s) => String(s).toLowerCase().includes(needle)),
    );
    const pages = Math.max(1, Math.ceil(list.length / filter.limit));
    filter.page = Math.max(1, Math.min(pages, filter.page));
    total.textContent = "共 " + list.length + " 条";
    info.textContent = filter.page + " / " + pages;
    prev.disabled = filter.page <= 1;
    next.disabled = filter.page >= pages;
    const start = (filter.page - 1) * filter.limit;
    body.replaceChildren();
    for (const item of list.slice(start, start + filter.limit)) {
      const tr = body.insertRow();
      const open = (edit) => go({ tab: "detail", id: item._id, edit });
      cell(
        tr,
        button(item.title, () => open(false), "link"),
        "y-name",
      );
      const method = el("span", "y-method", item.method);
      method.dataset.method = item.method;
      const path = cell(tr, method, "y-path");
      path.append(el("code", "", (ctx.project.basepath || "").replace(/\/$/, "") + (item.path || "")));
      cell(tr, item.api_opened == null ? "—" : item.api_opened ? "是" : "否", "y-open");
      const catName = byID.get(item.catid)?.name;
      cell(
        tr,
        button(
          catName || "—",
          () => {
            cat.value = item.catid;
            apply();
          },
          "link y-filter",
        ),
        "y-cat",
      );
      const done = item.status === "done";
      cell(
        tr,
        el(
          "span",
          done ? "y-done" : "y-wait",
          done ? "已完成" : item.status === "undone" ? "未完成" : item.status || "—",
        ),
      );
      const tagsCell = cell(tr, "", "y-tags");
      for (const name of item.tag || [])
        tagsCell.append(
          button(
            name,
            () => {
              tag.value = name;
              apply();
            },
            "y-tag",
          ),
        );
      if (!tagsCell.childElementCount) tagsCell.textContent = "—";
      cell(tr, timestamp(item.up_time), "y-time");
      cell(
        tr,
        writeBtn(ctx, "编辑", () => open(true)),
        "y-ops",
      );
    }
    if (!body.rows.length) cell(body.insertRow(), "当前筛选条件下没有接口", "y-empty").colSpan = 8;
    wrap.scrollTop = 0;
  }
  paint();
}

async function activity(ctx, page = 1) {
  const query = ctx.project ? { project_id: ctx.project._id } : { group_id: ctx.group._id };
  const log = el("div", "y-scroll y-events");
  ctx.root.replaceChildren(log);
  log.append(empty("正在加载动态…"));
  try {
    const data = await ctx.api("activity", { ...query, page });
    if (!log.isConnected) return;
    log.replaceChildren();
    for (const row of data.list) {
      const item = el("div", "y-event");
      item.append(el("time", "", timestamp(row.add_time)), el("span", "", plain(row.content) || row.username));
      log.append(item);
    }
    if (!data.list.length) log.append(empty("暂无动态"));
    const pager = el("footer", "y-pager");
    const prev = button("上一页", () => activity(ctx, page - 1)),
      next = button("下一页", () => activity(ctx, page + 1));
    prev.disabled = page <= 1;
    next.disabled = page >= data.pages;
    pager.append(spacer(), prev, el("span", "", page + " / " + Math.max(1, data.pages)), next);
    ctx.root.append(pager);
  } catch (e) {
    log.replaceChildren(empty(errorText(e)));
  }
}

async function bind(ctx, force = false) {
  const id = ctx?.connectionId || ctx?.connection?.id || ctx?.id || "";
  if (id && id === state.id && !force) return;
  const key = ++session;
  sequence = ++navEpoch;
  current = null;
  filter = initialFilter();
  document.querySelectorAll("dialog[open]").forEach((d) => d.close());
  $("category-form").reset();
  $("permissions-content").replaceChildren();
  $("jump").reset();
  $("tabs").replaceChildren();
  $("native").hidden = true;
  setReadOnly(true);
  message("toast");
  message("banner");
  Object.assign(state, {
    id,
    name: ctx?.connection?.name || ctx?.name || "YApi",
    base: "",
    groups: [],
    projects: [],
    group: null,
    project: null,
    catalog: null,
    defaultGroup: 0,
  });
  selectors();
  $("permissions-open").disabled = $("refresh").disabled = !id;
  $("home").disabled = $("jump-target").disabled = $("jump").querySelector("button").disabled = true;
  $("view").inert = false;
  $("view").removeAttribute("aria-busy");
  $("view").replaceChildren(empty(id ? "正在读取 YApi 分组…" : "请从 DBX 的 YApi 连接打开工作台"));
  if (!id) return;
  try {
    const data = await api("list_groups");
    if (key !== session) return;
    state.groups = data.groups;
    state.base = data.base_url;
    state.defaultGroup = data.default_group;
    setReadOnly(data.read_only !== false);
    $("home").disabled = $("jump-target").disabled = $("jump").querySelector("button").disabled = false;
    await go({ gid: state.defaultGroup, tab: "projects" }, true);
  } catch (e) {
    if (key === session) $("view").replaceChildren(empty(errorText(e)));
  }
}
$("home").onclick = () => go({ gid: state.defaultGroup, tab: "projects" });
$("group").onchange = () => go({ gid: Number($("group").value), tab: "projects" });
$("project").onchange = () =>
  go(
    $("project").value
      ? { pid: Number($("project").value), tab: "interfaces" }
      : { gid: state.group._id, tab: "projects" },
  );
$("refresh").onclick = reload;
$("jump").onsubmit = async (e) => {
  e.preventDefault();
  const input = $("jump-target"),
    value = input.value;
  try {
    const previous = current;
    await go(jump(value));
    if (current !== previous && value === input.value) input.value = "";
  } catch (err) {
    message("banner", errorText(err));
  }
};
function theme() {
  document.documentElement.dataset.theme =
    host?.theme?.appearance || (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
}
bindPermissions();
theme();
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", theme);
(async () => {
  if (!host) throw Error("请从 DBX 的 YApi 连接打开工作台");
  await host.ready;
  theme();
  host.onTheme?.(theme);
  host.onContext?.(bind);
  await bind(host.context);
})().catch((err) => message("banner", errorText(err)));
