(() => {
  "use strict";

  const roles = { owner: "组长", dev: "开发者", guest: "访客", admin: "管理员", member: "非成员" };
  const roleName = (role) => roles[role] || role || "未分配";
  const targetName = (target) => target.name || target.group_name || "#" + target._id;
  const userName = (user) => user.username || user.email || "用户 #" + user.uid;
  const message = (error) => error?.message || String(error);

  function el(tag, cls = "", ...children) {
    const node = document.createElement(tag);
    node.className = cls;
    node.append(...children);
    return node;
  }
  const div = (cls, ...children) => el("div", cls, ...children);
  const hint = (text) => el("span", "ya-muted", text);
  const spacer = () => div("spacer");
  const label = (name, control) => el("label", "ya-label", name, control);

  function button(text, action, cls = "") {
    const node = el("button", cls, text);
    node.type = "button";
    node.onclick = action;
    return node;
  }
  function input(name, value, placeholder = "", type = "text") {
    const box = document.createElement("input");
    box.type = type;
    box.value = value ?? "";
    box.placeholder = placeholder;
    box.setAttribute("aria-label", name);
    box.autocomplete = "off";
    return box;
  }
  function select(name, value, options) {
    const box = document.createElement("select");
    box.setAttribute("aria-label", name);
    for (const [key, text] of Object.entries(options)) box.add(new Option(text, key));
    box.value = value;
    return box;
  }
  function rolePicker(name, value, owner) {
    return select(name, value, { guest: roles.guest, dev: roles.dev, ...(owner && { owner: roles.owner }) });
  }
  function toggle(name, value) {
    const control = input(name, "", "", "checkbox");
    control.className = "ya-toggle";
    control.checked = !!value;
    control.setAttribute("role", "switch");
    return control;
  }

  // Each workspace owns its dialogs. A response for a closed project can never
  // insert content into its successor, even when they share the same root.
  function workspace(ctx) {
    const shell = div("ya-admin");
    ctx.root.replaceChildren(shell);
    const alive = () => shell.isConnected && ctx.root.contains(shell);
    const showError = (err, retry) => {
      const box = div("ya-error", message(err));
      box.setAttribute("role", "alert");
      if (retry) box.append(button("重试", retry));
      return box;
    };
    function modal(title, content, submit, danger = false) {
      const box = el("dialog", "ya-modal");
      box.setAttribute("aria-label", title);
      const cancel = button("取消", () => box.close());
      const ok = button(submit, () => box.close("ok"), danger ? "ya-destructive" : "primary");
      box.append(div("ya-dialog-title", title), content, div("ya-dialog-foot", cancel, ok));
      shell.append(box);
      const result = new Promise((resolve) => {
        box.onclose = () => {
          box.remove();
          resolve(alive() && box.returnValue === "ok");
        };
      });
      box.showModal();
      return { box, ok, result };
    }
    const ask = (title, text, submit, danger) => modal(title, div("ya-dialog-body", text), submit, danger).result;
    function loading() {
      shell.replaceChildren(div("ya-empty", "加载中…"));
    }
    function failure(err, retry) {
      shell.replaceChildren(showError(err, retry));
    }
    return { shell, alive, showError, modal, ask, loading, failure };
  }

  function tabs(entries, active, change) {
    const bar = div("ya-tabs");
    for (const [key, title] of entries) {
      const tab = button(title, () => {
        if (key !== active) change(key);
      });
      tab.setAttribute("aria-pressed", String(active === key));
      bar.append(tab);
    }
    return bar;
  }

  async function members(ctx) {
    const ui = workspace(ctx);
    let project = !!ctx.project;
    let query = "",
      busy = false,
      serial = 0;
    ctx.canLeave = async () => !busy;

    async function load() {
      const seq = ++serial;
      const target = project ? ctx.project : ctx.group;
      const scope = project ? { project_id: target._id } : { group_id: target._id };
      const kind = project ? "项目" : "分组";
      const scopes =
        ctx.project && ctx.group?._id
          ? [
              ["project", "项目成员"],
              ["group", "分组成员"],
            ]
          : [];
      const toolbar = div("ya-row");
      if (scopes.length)
        toolbar.append(
          tabs(scopes, project ? "project" : "group", (key) => {
            if (busy) return;
            project = key === "project";
            query = "";
            load();
          }),
        );
      else toolbar.append(el("strong", "", kind + "成员"));
      toolbar.append(hint(targetName(target)));
      const body = div("ya-stack", div("ya-empty", "加载中…"));
      ui.shell.replaceChildren(toolbar, body);
      const active = () => seq === serial && ui.alive();
      let state;
      try {
        state = await ctx.api("list_members", scope);
      } catch (err) {
        if (active()) body.replaceChildren(ui.showError(err, load));
        return;
      }
      if (!active()) return;
      const writable = !ctx.readOnly && !state.private_group;
      const canManage = writable && state.can_manage;
      const status = div("ya-feedback");
      const results = div("ya-table-wrap");
      const count = hint("");
      const filter = input("筛选成员", query, "搜索成员名称或邮箱", "search");
      filter.oninput = () => {
        query = filter.value;
        renderTable();
      };
      const add = button("添加成员", addMember, "primary");
      add.disabled = !(writable && state.can_add);
      toolbar.append(spacer(), hint("我的角色 · " + roleName(state.role)), button("刷新", load));
      const search = div("ya-row", filter, count, spacer(), add);
      body.replaceChildren(search, status, results);
      if (state.private_group) status.append(div("ya-note", "个人分组不开放成员管理。"));
      else if (ctx.readOnly) status.append(div("ya-note", "当前连接为只读。"));
      renderTable();

      async function write(name, args, success) {
        if (busy || !active() || !writable) return;
        busy = true;
        ui.shell.inert = true;
        status.replaceChildren(hint("正在保存…"));
        try {
          await ctx.api(name, { ...scope, ...args, expected_revision: state.revision });
          if (!active()) return;
          ctx.notify(success);
          await load();
        } catch (err) {
          if (active()) status.replaceChildren(ui.showError(err));
        } finally {
          busy = false;
          ui.shell.inert = false;
        }
      }

      function renderTable() {
        const key = query.trim().toLowerCase();
        const rows = state.members.filter((row) =>
          [row.username, row.email, row.uid].some((v) =>
            String(v ?? "")
              .toLowerCase()
              .includes(key),
          ),
        );
        count.textContent = key ? rows.length + " / " + state.members.length + " 人" : "共 " + rows.length + " 人";
        if (!rows.length) {
          results.replaceChildren(div("ya-empty", key ? "没有匹配的成员" : "暂无成员"));
          return;
        }
        const headers = ["成员", "邮箱", "角色", ...(project ? ["消息通知"] : []), "操作"];
        const table = el("table", "ya-table");
        table.append(el("thead", "", el("tr", "", ...headers.map((h) => el("th", "", h)))));
        const tbody = el("tbody");
        table.append(tbody);
        for (const row of rows) {
          const name = userName(row),
            uid = row.uid;
          const who = div("ya-person", el("strong", "", name));
          if (uid === state.current_uid) who.append(el("span", "ya-badge", "我"));
          if (uid === state.owner_uid) who.append(el("span", "ya-badge", "创建者"));
          const role = el("td", "", roleName(row.role));
          const action = el("td", "", "—");
          const tr = el("tr", "", el("td", "", who), el("td", "", row.email || "—"), role);
          if (canManage && row.protected === false) {
            const choice = rolePicker(name + " 的角色", row.role, true);
            choice.onchange = async () => {
              const next = choice.value;
              choice.value = row.role;
              const text =
                "将" +
                kind +
                "「" +
                targetName(target) +
                "」中 " +
                name +
                " 的角色从" +
                roleName(row.role) +
                "改为" +
                roleName(next) +
                "？" +
                (next === "owner" ? "升为组长后，在此处无法再调整该成员的角色。" : "");
              if (await ui.ask("修改成员角色", text, "确认修改"))
                await write("change_member_role", { uid, role: next }, "已修改成员角色");
            };
            role.replaceChildren(choice);
            action.replaceChildren(
              button(
                "移除",
                async () => {
                  const text = "确认将 " + name + " 从" + kind + "「" + targetName(target) + "」中移除？";
                  if (await ui.ask("移除成员", text, "确认移除", true))
                    await write("remove_member", { uid }, "已移除成员");
                },
                "link ya-remove",
              ),
            );
          }
          if (project) {
            const notice = toggle(name + " 的邮件通知", row.email_notice);
            notice.disabled = !(writable && row.can_notice);
            notice.onchange = () => {
              const value = notice.checked;
              notice.checked = !!row.email_notice;
              write("change_member_notice", { uid, notice: value }, "邮件通知已更新");
            };
            tr.append(el("td", "", el("label", "ya-inline", notice, row.email_notice ? "已开启" : "已关闭")));
          }
          tr.append(action);
          Array.from(tr.cells).forEach((cell, i) => {
            cell.dataset.label = headers[i];
          });
          tbody.append(tr);
        }
        results.replaceChildren(table);
      }

      async function addMember() {
        const keyword = input("搜索用户", "", "输入用户名或邮箱", "search");
        const submit = button("搜索", searchUsers);
        const choices = div("ya-choices", hint("请先搜索，再选择要添加的用户。"));
        const picker = rolePicker("新成员角色", "dev", canManage);
        const title = "添加" + kind + "成员";
        const content = div(
          "ya-dialog-body ya-stack",
          hint(kind + " · " + targetName(target)),
          div("ya-row ya-search", keyword, submit),
          choices,
          label("成员角色", picker),
        );
        const dialog = ui.modal(title, content, "确认添加");
        const present = new Set(state.members.map((row) => row.uid));
        let selected,
          request = 0;
        dialog.ok.disabled = true;
        keyword.focus();
        keyword.oninput = () => {
          request++;
          selected = undefined;
          dialog.ok.disabled = true;
          choices.replaceChildren();
        };
        keyword.onkeydown = (event) => {
          if (event.key === "Enter" && !event.isComposing) searchUsers();
        };
        async function searchUsers() {
          const term = keyword.value.trim();
          if (!term || !active()) {
            keyword.focus();
            return;
          }
          const token = ++request;
          selected = undefined;
          dialog.ok.disabled = true;
          choices.replaceChildren(hint("正在搜索…"));
          try {
            const result = await ctx.api("search_users", { ...scope, keyword: term });
            if (!dialog.box.open || token !== request) return;
            choices.replaceChildren();
            if (!result.users.length) choices.append(hint("没有匹配的用户。"));
            for (const u of result.users) {
              const radio = input(userName(u), u.uid, "", "radio");
              radio.name = "ya-candidate";
              radio.disabled = present.has(u.uid);
              radio.onchange = () => {
                selected = u;
                dialog.ok.disabled = false;
              };
              const item = el("label", "ya-choice", radio, div("", userName(u), div("ya-muted", u.email || "—")));
              if (radio.disabled) item.append(spacer(), hint("已加入"));
              choices.append(item);
            }
          } catch (err) {
            if (dialog.box.open && token === request) choices.replaceChildren(ui.showError(err));
          }
        }
        if ((await dialog.result) && selected) {
          if (
            picker.value === "owner" &&
            !(await ui.ask("添加组长", "确认将 " + userName(selected) + " 添加为" + kind + "组长？", "确认添加"))
          )
            return;
          await write("add_member", { uid: selected.uid, role: picker.value }, "已添加成员");
        }
      }
    }
    await load();
  }

  function basicSettings(ctx, state, fields) {
    const project = !!ctx.project;
    const title = project ? "项目" : "分组";
    const controls = new Map();
    function field(key, name, control) {
      fields.append(label(name, control));
      controls.set(key, control);
      return control;
    }
    function text(key, name, placeholder) {
      return field(key, name, input(name, state[key], placeholder));
    }
    function description(key) {
      const desc = field(key, "描述", document.createElement("textarea"));
      desc.rows = 4;
      desc.value = state[key] ?? "";
      return desc;
    }
    function flag(key, name, info) {
      const control = toggle(name, state[key]);
      controls.set(key, control);
      fields.append(el("label", "ya-flag", div("", name, div("ya-muted", info)), control));
    }
    const name = text(project ? "name" : "group_name", title + "名称", "请输入" + title + "名称");
    name.required = true;
    if (!project) {
      const desc = description("group_desc");
      const custom = state.custom_field || {};
      const enabled = toggle("接口自定义字段", custom.enable);
      const key = input("字段名称", custom.name, "例如，需求编号");
      fields.append(el("label", "ya-flag", "接口自定义字段", enabled), label("字段名称", key));
      const sync = () => {
        key.disabled = !enabled.checked;
        key.required = enabled.checked;
      };
      enabled.onchange = sync;
      sync();
      return {
        action: "update_group_settings",
        read: () => ({
          group_name: name.value.trim(),
          group_desc: desc.value,
          custom_field: { enable: enabled.checked, name: key.value.trim() },
        }),
      };
    }

    const access = select("权限", state.project_type || "private", { private: "私有", public: "公开" });
    field("project_type", "权限", access);
    const path = text("basepath", "接口基本路径", "留空表示根路径");
    const mock = el("code", "ya-url");
    const updateURL = () => {
      const base = (ctx.baseUrl || "").replace(/\/+$/, "");
      const suffix = path.value.trim().replace(/^\/+/, "");
      mock.textContent = base + "/mock/" + state._id + (suffix ? "/" + suffix : "");
    };
    path.oninput = updateURL;
    updateURL();
    fields.append(div("ya-label", "MOCK 地址", mock));
    description("desc");
    flag("strice", "Mock 严格模式", "校验 Query 和表单必填字段及 JSON Schema。");
    flag("is_json5", "开启 JSON5", "允许在接口请求体和返回值中使用 JSON5。");
    flag("switch_notice", "默认开启消息通知", "控制原站编辑接口时的默认选项。工作台仅在本次勾选后通知。");

    // Send only changed project fields. Older YApi versions omit some flags.
    const read = () =>
      Object.fromEntries(
        Array.from(controls, ([key, node]) => [
          key,
          node.type === "checkbox" ? node.checked : key === "desc" ? node.value : node.value.trim(),
        ]),
      );
    const initial = read();
    return {
      action: "update_project_settings",
      read: () => Object.fromEntries(Object.entries(read()).filter(([key, value]) => initial[key] !== value)),
    };
  }

  function listSettings(mode, state, fields, edited, editable) {
    const env = mode === "env";
    const title = env ? "环境" : "标签";
    const source = state[mode] || [];
    const block = div("ya-stack");
    const rows = [];
    const empty = div("ya-empty", "暂无" + title);
    const add = button("添加" + title, () => {
      addRow({}).focus();
      edited();
    });
    if (env)
      fields.append(
        div(
          "ya-note",
          "含请求头、全局变量或敏感地址的环境只可修改名称，其余环境可修改地址。请在原站管理请求头和全局变量。",
        ),
      );
    fields.append(block, empty);
    if (editable) fields.append(div("ya-row", add));

    function addRow(item) {
      const name = input(title + "名称", item.name, title + "名称");
      name.required = true;
      const locked = env && !!(item.masked || item.header_count || item.global_count);
      const value = env
        ? input("环境地址", item.domain, item.masked ? "敏感地址已隐藏" : "https://example.com")
        : input("标签描述", item.desc, "选填");
      value.readOnly = locked;
      if (env && item.source_index == null) value.required = true;
      const row = div("ya-list-item", label(title + "名称", name), label(env ? "环境地址" : "标签描述", value));
      const entry = { item, name, value };
      rows.push(entry);
      if (env && item.source_index != null) {
        row.append(
          div(
            "ya-counters",
            hint("请求头 " + (item.header_count || 0)),
            hint("全局变量 " + (item.global_count || 0)),
          ),
        );
      } else if (editable) {
        row.append(
          button(
            "移除",
            () => {
              rows.splice(rows.indexOf(entry), 1);
              row.remove();
              empty.hidden = !!rows.length;
              edited();
            },
            "link ya-remove",
          ),
        );
      }
      empty.hidden = true;
      block.append(row);
      return name;
    }
    source.forEach(addRow);
    return {
      action: env ? "update_project_env" : "update_project_tags",
      read: () => ({
        [mode]: rows.map(({ item, name, value }) => {
          // Bind edits to their original environment, including index zero.
          if (!env) return { name: name.value.trim(), desc: value.value };
          const result = { name: name.value.trim(), domain: item.masked ? "" : value.value.trim() };
          if (item.source_index != null) result.source_index = item.source_index;
          return result;
        }),
      }),
    };
  }

  function originalSettings(ctx) {
    const path = "/project/" + ctx.project._id + "/setting";
    const content = div("ya-fields", div("ya-note", "以下操作在 YApi 原站完成。"));
    for (const [name, detail] of [
      ["请求配置", "维护项目的请求处理规则。"],
      ["token 配置", "在原站查看或重置项目令牌。"],
      ["全局 Mock 脚本", "在原站修改或调试 Mock 脚本。"],
    ]) {
      const open = button("打开原站 ↗", () => ctx.openNative(path));
      open.setAttribute("aria-label", "在原站管理" + name);
      content.append(div("ya-flag", div("", name, div("ya-muted", detail)), open));
    }
    content.append(
      div(
        "ya-flag",
        div("", "数据管理", div("ya-muted", "在原站导入或导出项目接口。")),
        button("前往数据管理 ↗", () => ctx.openNative("/project/" + ctx.project._id + "/data")),
      ),
    );
    return content;
  }

  async function settings(ctx) {
    const ui = workspace(ctx);
    const project = !!ctx.project;
    const scope = project ? { project_id: ctx.project._id } : { group_id: ctx.group._id };
    const entries = [
      ["basic", "项目配置"],
      ["env", "环境配置"],
      ["tag", "Tag 设置"],
      ["more", "更多设置"],
    ];
    let state,
      current = "basic",
      dirty = false,
      busy = false;
    ctx.canLeave = async () =>
      !busy && (!dirty || (await ui.ask("尚未保存", "离开后将丢弃本页的修改。", "丢弃修改", true)));

    async function load() {
      ui.loading();
      try {
        state = await ctx.api(project ? "get_project_settings" : "get_group_settings", scope);
        if (ui.alive()) draw();
      } catch (err) {
        if (ui.alive()) ui.failure(err, load);
      }
    }
    function draw() {
      dirty = false;
      const list = current === "env" || current === "tag";
      const canEdit = !ctx.readOnly && (list ? state.can_edit : state.can_manage);
      const title = project
        ? tabs(entries, current, async (key) => {
            if (!(await ctx.canLeave()) || !ui.alive()) return;
            current = key;
            draw();
          })
        : el("strong", "", "分组设置");
      const top = div(
        "ya-row",
        title,
        spacer(),
        hint("我的角色 · " + roleName(state.role)),
        button("刷新", async () => {
          if ((await ctx.canLeave()) && ui.alive()) {
            dirty = false;
            await load();
          }
        }),
      );
      const groupName = ctx.group ? targetName(ctx.group) : "#" + state.group_id;
      const meta = project ? "项目 ID " + state._id + " · 所属分组 " + groupName : "分组 ID " + state._id;
      const panel = div("ya-panel", div("ya-panel-head", el("strong", "", targetName(state)), hint(meta)));
      ui.shell.replaceChildren(top, panel);
      if (current === "more") {
        panel.append(originalSettings(ctx));
        return;
      }
      if (!canEdit) {
        const reason = ctx.readOnly
          ? "当前连接为只读。"
          : !project && state.private_group
            ? "个人分组不开放设置修改。"
            : "当前角色只能查看此页配置。";
        panel.append(div("ya-note", reason));
      }
      const fields = el("fieldset", "ya-fields");
      fields.disabled = !canEdit;
      const editor = list
        ? listSettings(current, state, fields, changed, canEdit)
        : basicSettings(ctx, state, fields);
      panel.append(fields);
      if (list && current === "env")
        panel.append(
          div(
            "ya-native",
            button("在原站管理环境 ↗", () => ctx.openNative("/project/" + ctx.project._id + "/setting"), "link"),
          ),
        );
      if (!canEdit) return;
      const initial = JSON.stringify(editor.read());
      const save = button("保存", submit, "primary");
      const discard = button("撤销修改", async () => {
        if ((await ctx.canLeave()) && ui.alive()) draw();
      });
      const indicator = hint("");
      const errors = div("ya-feedback");
      fields.addEventListener("input", changed);
      fields.addEventListener("change", changed);
      panel.append(div("ya-save", errors, div("ya-row", indicator, spacer(), discard, save)));
      changed();

      function changed() {
        dirty = JSON.stringify(editor.read()) !== initial;
        discard.disabled = save.disabled = !dirty;
        indicator.textContent = dirty ? "有未保存的修改" : "";
      }
      async function submit() {
        if (!dirty || busy || !ui.alive()) return;
        for (const field of fields.elements) {
          if (field.reportValidity && !field.reportValidity()) return;
        }
        const payload = editor.read();
        if (
          payload.project_type === "public" &&
          !(await ui.ask("公开项目", "公开后，任何人都可以搜索和查看此项目。确认公开？", "确认公开"))
        )
          return;
        if (payload.tag) {
          const names = new Set(payload.tag.map((t) => t.name));
          const missing = state.tag.filter((t) => !names.has(t.name));
          if (
            missing.length &&
            !(await ui.ask(
              "保存标签",
              "将移除或重命名以下标签：" + missing.map((t) => t.name).join("、"),
              "确认保存",
              true,
            ))
          )
            return;
        }
        if (!ui.alive()) return;
        busy = true;
        ui.shell.inert = true;
        errors.replaceChildren();
        save.textContent = "保存中…";
        try {
          await ctx.api(editor.action, { ...scope, ...payload, expected_revision: state.revision });
          if (!ui.alive()) return;
          dirty = false;
          ctx.notify("设置已保存");
          try {
            await ctx.refresh();
          } catch (err) {
            ctx.notify("设置已保存，刷新项目列表失败。" + message(err));
          }
          if (ui.alive()) await load();
        } catch (err) {
          if (ui.alive()) errors.replaceChildren(ui.showError(err));
        } finally {
          save.textContent = "保存";
          ui.shell.inert = false;
          busy = false;
        }
      }
    }
    await load();
  }

  window.YApiAdmin = { members, settings };
})();
