"use strict";

function bindPermissions() {
  const dialog = $("permissions"),
    content = $("permissions-content"),
    save = $("permissions-save");
  let tab,
    settings,
    serial = 0,
    enabled,
    allowed;

  function checkbox(text, checked, change, name) {
    const label = el("label", "permission"),
      tick = el("input");
    tick.type = "checkbox";
    tick.checked = checked;
    tick.onchange = () => change(tick.checked);
    label.append(tick, el("span", "", text));
    if (name) label.append(el("code", "", name));
    return label;
  }
  function render() {
    const restarting = enabled && !settings.policy.enabled;
    content.replaceChildren(
      el(
        "p",
        "note",
        "仅控制当前连接的 MCP 调用，保留 DBX 全局与 YApi 账号的授权限制。成员、分类与项目设置只在工作台中管理。",
      ),
      checkbox("启用 AI/MCP", enabled, (value) => {
        enabled = value;
        allowed = new Set(value ? settings.tools.filter((t) => t.access === "read").map((t) => t.name) : []);
        render();
      }),
    );
    for (const [group, title] of [
      ["read", "查询文档"],
      ["write", "编写文档"],
    ]) {
      const box = el("fieldset");
      box.append(el("legend", "", title));
      for (const tool of settings.tools.filter((t) => t.group === group)) {
        const check = checkbox(
          tool.label || tool.name,
          enabled && allowed.has(tool.name),
          (value) => {
            if (value) allowed.add(tool.name);
            else allowed.delete(tool.name);
          },
          tool.name,
        );
        check.querySelector("input").disabled = !enabled || restarting || (settings.readOnly && group === "write");
        box.append(check);
      }
      content.append(box);
    }
    content.append(el("p", "note", "MCP 写入工具保存后直接修改 YApi 文档，仅开启需要的工具。"));
    if (restarting) content.append(el("p", "note", "重新启用后仅开放文档查询，保存后可单独授权其他工具。"));
    if (settings.readOnly) content.append(el("p", "note", "当前连接为只读，写入工具已禁用。"));
  }

  function showLog(entries) {
    content.replaceChildren();
    if (!entries.length) content.append(el("p", "empty", "暂无调用记录"));
    for (const item of entries) {
      const row = el("div", "audit-entry");
      row.append(
        el("time", "", timestamp(item.time)),
        el("code", "", item.tool),
        el("b", item.success ? "ok" : "failed", item.success ? "成功" : "失败"),
      );
      const details = [
        item.project_id && "项目 " + item.project_id,
        item.interface_id && "接口 " + item.interface_id,
        item.revision == null ? "" : "权限版本 " + item.revision,
      ].filter(Boolean);
      if (details.length) row.append(el("small", "", details.join(" · ")));
      content.append(row);
    }
  }

  async function load(next) {
    const token = ++serial;
    tab = next;
    const audit = next === "audit";
    $("policy-tab").setAttribute("aria-pressed", String(!audit));
    $("audit-tab").setAttribute("aria-pressed", String(audit));
    save.hidden = audit;
    save.disabled = true;
    settings = null;
    message("permissions-error");
    content.replaceChildren(el("p", "empty", "正在读取…"));
    try {
      const result = await rpc(audit ? "yapi/audit" : "mcp/settings/get");
      if (serial !== token || !dialog.open) return;
      if (audit) return showLog(result.entries || []);
      settings = result;
      setReadOnly(result.readOnly !== false);
      enabled = settings.policy.enabled;
      allowed = new Set(
        settings.tools
          .filter((t) => (!state.readOnly || t.group === "read") && settings.policy.allowedTools.includes(t.name))
          .map((t) => t.name),
      );
      render();
      save.disabled = false;
    } catch (error) {
      if (serial !== token || !dialog.open) return;
      content.replaceChildren();
      message("permissions-error", errorText(error));
    }
  }
  $("permissions-open").onclick = () => {
    $("permissions-connection").textContent = state.name + " · 当前连接";
    dialog.inert = false;
    dialog.showModal();
    load("config");
  };
  $("policy-tab").onclick = () => {
    if (tab !== "config") load("config");
  };
  $("audit-tab").onclick = () => {
    if (tab !== "audit") load("audit");
  };
  $("permissions-reload").onclick = () => load(tab);
  $("permissions-cancel").onclick = $("permissions-close").onclick = () => dialog.close();
  dialog.oncancel = (event) => {
    if (dialog.inert) event.preventDefault();
  };
  save.onclick = async () => {
    if (!settings || save.disabled) return;
    const token = ++serial;
    dialog.inert = true;
    message("permissions-error");
    try {
      await rpc("mcp/settings/set", { enabled, allowedTools: [...allowed], revision: settings.policy.revision });
      if (serial === token && dialog.open) {
        dialog.close();
        toast("当前连接的 MCP 权限已保存");
      }
    } catch (error) {
      if (serial === token && dialog.open) message("permissions-error", errorText(error));
    } finally {
      if (serial === token) dialog.inert = false;
    }
  };
}
