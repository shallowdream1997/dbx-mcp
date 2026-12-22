"use strict";

async function productProjects() {
  // Test-task options are already scoped to the chosen product. Project members
  // without test-task privileges can still use the ordinary project listing.
  try {
    const options = await ensureTestOptions();
    if (Array.isArray(options.projects)) return options.projects.filter((item) => Number(item.value) > 0);
  } catch (_) {}
  const projects = await rpc("zentao/projects", { productId: state.productId });
  return projects.map((project) => ({ value: String(project.id), label: project.name }));
}

async function showBuilds() {
  const token = ++seq.builds;
  const status = $("builds-status");
  const table = $("build-table");
  status.textContent = "读取版本…";
  status.hidden = false;
  table.hidden = true;
  try {
    const projects = await productProjects();
    if (token !== seq.builds) return;
    const matching = projects.find((p) => Number(p.value) === state.buildProjectId);
    state.buildProjectId = matching ? Number(matching.value) : 0;
    state.buildProjectCombo._setOptions([{ value: "", label: "请选择迭代" }, ...projects], matching?.value || "");
    if (!matching) {
      status.textContent = projects.length ? "请选择迭代查看版本" : "当前产品没有可选迭代";
      return;
    }
    const result = await rpc("zentao/project/builds", { productId: state.productId, projectId: state.buildProjectId });
    if (token !== seq.builds) return;
    const builds = result.filter((item) => Number(item.value) > 0);
    const rows = $("build-rows");
    rows.replaceChildren();
    if (!builds.length) { status.textContent = "此迭代暂无版本"; return; }
    for (const build of builds) {
      const row = el("tr");
      const controls = el("td", "row-actions");
      if (!stateReadOnly()) {
        const link = el("button", "action-confirm", "关联需求");
        link.type = "button";
        link.onclick = () => openBuildLinks(Number(build.value), build.label, state.buildProjectId);
        const test = el("button", "", "提交测试");
        test.type = "button";
        test.onclick = () => openCreateTestTask({ projectId: state.buildProjectId, build });
        controls.append(link, test);
      } else controls.textContent = "—";
      row.append(el("td", "id", "#" + build.value), el("td", "title", build.label), el("td", "", matching.label), controls);
      rows.appendChild(row);
    }
    status.hidden = true;
    table.hidden = false;
  } catch (error) {
    if (token !== seq.builds) return;
    status.textContent = "读取版本失败";
    reportError(error);
  }
}

async function openBuildCreate() {
  const productId = state.productId;
  const projects = await productProjects();
  let owners = state.testOptions?.owners || [];
  if (!owners.length) owners = userOptions(await rpc("zentao/users", { productId }), false);
  if (state.productId !== productId) return;
  const account = state.user?.account || "";
  const builders = owners.some((item) => item.value === account) || !account
    ? owners : [{ value: account, label: state.user.realname || account }, ...owners];
  openModal({
    title: "创建版本", submitLabel: "创建版本",
    fields: [
      { key: "projectId", label: "所属迭代", type: "combobox", required: true, options: projects, value: state.buildProjectId || "" },
      { key: "name", label: "版本名称", required: true },
      { key: "builder", label: "构建者", type: "combobox", required: true, options: builders, value: account },
      { key: "date", label: "打包日期", type: "date", required: true, value: isoDate(0) },
      { key: "description", label: "版本描述", type: "richtext" },
    ],
    onSubmit: async ({ projectId, name, builder, date, description }) => {
      const result = await rpc("zentao/build/create", { productId, projectId: Number(projectId), name, builder, date, description });
      state.buildProjectId = Number(projectId);
      showToast(result?.buildId ? "已创建版本 #" + result.buildId : "版本已创建");
      showBuilds();
    },
  });
}

function storyIdsFromInput(input, selected) {
  const ids = new Set(selected);
  const tokens = input.trim().split(/[\s,，、]+/).filter(Boolean);
  for (const token of tokens) {
    if (!/^#?[1-9]\d*$/.test(token)) throw new Error("请填写有效的需求 ID，多个 ID 用空格或逗号分隔");
    const id = Number(token.replace(/^#/, ""));
    if (!Number.isSafeInteger(id)) throw new Error("需求 ID 超出范围");
    ids.add(id);
  }
  if (!ids.size) throw new Error("请勾选需求或填写需求 ID");
  return Array.from(ids);
}

function openBuildLinks(buildId, buildName, projectId) {
  const selected = new Set();
  openModal({
    title: "关联需求 · " + buildName, submitLabel: "关联需求",
    fields: [{ key: "ids", label: "按需求 ID 添加", placeholder: "多个 ID 用空格或逗号分隔" }],
    onSubmit: async ({ ids }) => {
      const storyIds = storyIdsFromInput(ids, selected);
      await rpc("zentao/build/link-stories", { buildId, storyIds });
      showToast("已关联 " + storyIds.length + " 条需求");
    },
  });
  const list = el("div", "story-choices");
  const more = el("button", "", "加载更多需求");
  more.type = "button";
  $("modal-body").append(list, more);
  let page = 1, total = 0;
  async function load() {
    more.disabled = true;
    more.textContent = "读取迭代需求…";
    try {
      const result = await rpc("zentao/project/stories", { projectId, moduleId: 0, page, pageSize: 50, recTotal: total });
      if (!list.isConnected) return;
      total = result.total;
      for (const story of result.items || []) {
        const label = el("label");
        const input = el("input");
        input.type = "checkbox";
        const id = Number(story.id);
        input.onchange = () => input.checked ? selected.add(id) : selected.delete(id);
        label.append(input, el("span", "", "#" + id + " " + story.title));
        list.appendChild(label);
      }
      if (!list.children.length) list.textContent = "迭代需求列表为空";
      more.hidden = page >= (result.pageTotal || 1);
      more.textContent = "加载更多需求";
      page++;
    } catch (error) {
      more.textContent = "重新读取迭代需求";
      if (list.isConnected) { $("modal-error").textContent = normalizeError(error).detail; $("modal-error").hidden = false; }
    } finally { more.disabled = false; }
  }
  more.onclick = load;
  load();
}

async function openStoryCreate() {
  const productId = state.productId;
  const projects = await productProjects();
  if (state.productId !== productId) return;
  const preferred = state.story.scope === "project" ? state.story.projectId : state.buildProjectId;
  const projectId = projects.some((option) => Number(option.value) === preferred) ? preferred : "";
  let revision = 0, loadedProject = 0;
  const optionsFor = (key) => $("modal-body").querySelector('[data-field="' + key + '"]');
  async function changeProject(value) {
    const token = ++revision;
    const picker = optionsFor("projectId");
    loadedProject = 0;
    for (const key of ["moduleId", "planId", "reviewer", "priority"]) optionsFor(key)._setOptions([], "");
    try {
      const options = await rpc("zentao/story/form-options", { productId, projectId: Number(value) });
      if (token !== revision || !picker.isConnected || $("modal").hidden) return;
      for (const [field, key] of [["moduleId", "modules"], ["planId", "plans"], ["reviewer", "reviewers"], ["priority", "priorities"]]) {
        const items = options[key] || [];
        const selected = items.find((opt) => opt.selected)?.value;
        optionsFor(field)._setOptions([{ value: "", label: "请选择" }, ...items.filter((opt) => String(opt.value) !== "")], selected ?? "");
      }
      loadedProject = Number(value);
      $("modal-error").hidden = true;
    } catch (error) {
      if (token === revision && picker.isConnected) { $("modal-error").textContent = normalizeError(error).detail; $("modal-error").hidden = false; }
    }
  }
  openModal({
    title: "创建需求", submitLabel: "创建需求",
    fields: [
      { key: "projectId", label: "所属迭代", type: "combobox", required: true, options: projects, value: projectId },
      { key: "title", label: "需求名称", required: true },
      { key: "moduleId", label: "所属模块", type: "combobox", required: true },
      { key: "planId", label: "所属计划", type: "combobox", required: true },
      { key: "priority", label: "优先级", type: "combobox", required: true },
      { key: "review", label: "需求评审", type: "select", required: true,
        options: [{ value: "", label: "请选择评审方式" }, { value: "review", label: "指派评审人" }, { value: "skip", label: "不需要评审" }] },
      { key: "reviewer", label: "评审人", type: "combobox" },
      { key: "description", label: "需求描述", type: "richtext" },
      { key: "acceptance", label: "验收标准", type: "richtext" },
    ],
    onChange: (change) => {
      if (change.key === "projectId") changeProject(change.value);
      if (change.key === "review") optionsFor("reviewer").hidden = change.value !== "review";
    },
    onSubmit: async (form) => {
      if (Number(form.projectId) !== loadedProject) throw new Error("请重新选择迭代，等表单选项读取完成后再提交");
      if (form.review === "review" && !form.reviewer) throw new Error("请选择评审人");
      const result = await rpc("zentao/story/create", {
        productId, projectId: loadedProject, title: form.title, moduleId: Number(form.moduleId),
        planId: Number(form.planId), priority: Number(form.priority), noReview: form.review === "skip",
        reviewer: form.review === "review" ? form.reviewer : "", description: form.description, acceptance: form.acceptance,
      });
      showToast(result?.storyId ? "已创建需求 #" + result.storyId : "需求已创建");
      loadStories();
    },
  });
  optionsFor("reviewer").hidden = true;
  if (projectId) changeProject(projectId);
}

function bindPermissions() {
  const dialog = $("permissions"), fields = $("permission-fields"), log = $("permission-log");
  const configTab = $("permission-config"), auditTab = $("permission-audit"), save = $("permission-save");
  const message = $("permission-message");
  const groups = { query: "查询诊断", bugs: "Bug 管理", builds: "版本管理", stories: "需求管理", testing: "测试单" };
  let settings, enabled, allowed, page, serial = 0;

  function notice(text) {
    message.hidden = !text;
    message.textContent = text || "";
  }

  function checkbox(label, checked, change) {
    const wrap = el("label", "permission-check");
    const tick = el("input");
    tick.type = "checkbox";
    tick.checked = checked;
    tick.onchange = () => change(tick.checked);
    wrap.append(tick, el("span", "", label));
    return { wrap, tick };
  }

  function render() {
    fields.replaceChildren();
    fields.appendChild(el("p", "permission-note", "权限仅作用于当前连接。DBX 的 MCP 全局授权和禅道账号权限同时生效。"));
    const master = checkbox("启用 AI/MCP", enabled, (value) => {
      enabled = value;
      if (enabled) allowed = new Set(settings.tools.filter((tool) => tool.group === "query").map((tool) => tool.name));
      render();
    });
    fields.appendChild(master.wrap);
    const byGroup = new Map();
    for (const tool of settings.tools) {
      if (!byGroup.has(tool.group)) byGroup.set(tool.group, []);
      byGroup.get(tool.group).push(tool);
    }
    for (const [group, tools] of byGroup) {
      const section = el("fieldset");
      const legend = el("legend");
      const details = el("details");
      const summary = el("summary", "", "查看具体工具 · " + tools.length);
      details.appendChild(summary);
      const permitted = tools.filter((tool) => !settings.readOnly || tool.group === "query");
      const checks = [];
      const groupControl = checkbox(groups[group] || group, false, (active) => {
        for (const tool of permitted) active ? allowed.add(tool.name) : allowed.delete(tool.name);
        sync();
      });
      function sync() {
        for (const [tool, tick] of checks) {
          tick.disabled = !enabled || !settings.policy.enabled || !permitted.includes(tool);
          tick.checked = enabled && permitted.includes(tool) && allowed.has(tool.name);
        }
        const count = checks.filter(([, tick]) => tick.checked).length;
        groupControl.tick.disabled = !enabled || !settings.policy.enabled || !permitted.length;
        groupControl.tick.checked = permitted.length > 0 && count === permitted.length;
        groupControl.tick.indeterminate = count > 0 && count < permitted.length;
      }
      for (const tool of tools) {
        const { wrap, tick } = checkbox(tool.label || tool.name, allowed.has(tool.name), (active) => {
          if (active) allowed.add(tool.name); else allowed.delete(tool.name);
          sync();
        });
        checks.push([tool, tick]);
        wrap.title = tool.name;
        details.appendChild(wrap);
      }
      sync();
      legend.appendChild(groupControl.wrap);
      section.append(legend, details);
      fields.appendChild(section);
    }
    if (enabled && !settings.policy.enabled) fields.appendChild(el("p", "permission-note", "重新启用将恢复查询权限。保存后可单独授权写入工具。"));
    if (settings.readOnly) fields.appendChild(el("p", "permission-note", "当前连接为只读，写入工具已禁用。"));
  }

  async function load(which) {
    page = which;
    const token = ++serial, audit = page === "audit";
    fields.hidden = audit;
    log.hidden = !audit;
    save.hidden = audit;
    save.disabled = true;
    configTab.setAttribute("aria-pressed", String(!audit));
    auditTab.setAttribute("aria-pressed", String(audit));
    (audit ? log : fields).replaceChildren();
    notice("正在读取…");
    try {
      if (audit) {
        const result = await rpc("zentao/audit");
        if (token !== serial || !dialog.open) return;
        const entries = result.entries || [];
        if (!entries.length) log.appendChild(el("p", "empty", "暂无调用记录"));
        for (const entry of entries) {
          const row = el("div", "audit-entry");
          const date = new Date(Number(entry.time) * 1000);
          row.append(el("time", "", date.toLocaleString()), el("span", "", entry.tool), el("b", entry.success ? "ok" : "", entry.success ? "成功" : "失败"));
          log.appendChild(row);
        }
      } else {
        const result = await rpc("mcp/settings/get");
        if (token !== serial || !dialog.open) return;
        settings = result;
        enabled = result.policy.enabled;
        allowed = new Set(result.policy.allowedTools.filter((name) => !result.readOnly || result.tools.some((tool) => tool.name === name && tool.group === "query")));
        render();
        save.disabled = false;
      }
      notice("");
    } catch (error) {
      if (token === serial && dialog.open) notice(normalizeError(error).detail);
    }
  }

  function show(which) {
    if (page !== which) load(which);
  }
  configTab.onclick = () => show("config");
  auditTab.onclick = () => show("audit");
  $("permission-help").onclick = () => {
    const name = host.context?.connection?.name || state.baseUrl || "";
    $("permissions-connection").textContent = (name || "禅道 Pro") + " · 当前连接";
    dialog.showModal();
    load("config");
  };
  $("permissions-x").onclick = $("permission-close").onclick = () => dialog.close();
  $("permission-reload").onclick = () => load(page);
  save.onclick = async () => {
    if (!settings || save.disabled) return;
    const token = ++serial;
    save.disabled = true;
    fields.inert = true;
    try {
      await rpc("mcp/settings/set", { enabled, allowedTools: [...allowed], revision: settings.policy.revision });
      if (token === serial && dialog.open) { dialog.close(); showToast("当前连接的权限已保存"); }
    } catch (error) {
      if (token === serial && dialog.open) { notice(normalizeError(error).detail); save.disabled = false; }
    } finally { fields.inert = false; }
  };
  dialog.addEventListener("close", () => { serial++; settings = null; });
}
