# YApi · DBX MCP 插件 0.2.0

作者 **angang.zhou** · [DBX Store 发布者记录](https://github.com/t8y2/dbx-store/blob/main/publishers/ux168.json) · Proprietary

在 DBX 顶部选择分组和项目，或直接粘贴当前站点的链接。工作台提供接口列表、接口分类、项目 Wiki、动态、成员管理和设置。点击「保存到 YApi」会将修改写入当前连接指向的 YApi。

[0.2.0 发布记录与候选安装包](https://github.com/shallowdream1997/dbx-mcp/releases/tag/yapi-v0.2.0) · [DBX Store](https://github.com/t8y2/dbx-store)

## 安装与连接

1. 适用于 DBX 0.6.79 及以上版本。建议在 DBX 插件中心安装已审核签名的 YApi 插件。GitHub Releases 提供的是未签名候选包，原生程序以当前用户权限运行。
2. 已有连接可以继续使用。新建 **YApi** 连接时，填写自己信任的 YApi 分组网址（如 `https://yapi.example.org/group/1`）、邮箱和密码。请先核对站点地址，再测试连接。DBX 的「只读」同时限制工作台和 MCP 写入。
3. 使用顶部的分组、项目选择器，或输入项目 ID（例如 `42`），点击「打开」。插件会切换到该项目所属的分组。也支持当前站点的分组、项目、分类和接口详情链接。

## 数据与权限

原生后端通过 HTTP(S) 与连接中配置的 YApi 服务通信，建议使用 HTTPS。登录会将邮箱和密码发给该服务，登录会话保存在内存中。插件按连接在 DBX 插件数据目录保存 MCP 权限与简要调用记录。启用 MCP 后，获授权的外部客户端可读取对应的接口文档和 Wiki。请根据文档的敏感程度决定授权范围。

工作台使用 `host.workbench`。原站跳转仅在用户点击后尝试打开受 `host.openUrl:https://sre-yapi.ux168.cn` 限制的站点，其他站点会显示目标地址供手动打开。公共安装包不预填登录站点。

## 工作台

以下截图均由本地模拟服务生成，仅用于展示布局。实际内容与可操作项以当前连接的项目、账号角色和只读设置为准。

| 页面 | 可以做什么 |
| --- | --- |
| [分组项目](docs/projects.png) | 切换分组、按名称或 ID 筛选，个人空间分别展示我的项目和我的关注。顶部另有成员列表、分组动态与分组设置 |
| [接口列表](docs/interfaces.png) | 按分类、状态、Tag 筛选，按标题、路径、方法或 ID 搜索。显示路径前缀、开放状态、更新时间和编辑入口，缺失的开放状态用「—」标识 |
| [接口分类](docs/categories.png) | 查看分类简介和接口数量，保留空分类。点击名称筛选接口，也可以新增或编辑分类 |
| [预览](docs/preview.png) | 查看接口基本信息、Mock 地址、备注、Headers、Query、路径参数、请求体和返回内容。JSON Schema 可以展开字段、查看结构示例或复制源码。结构示例由 Schema 生成 |
| [编辑](docs/edit.png) | 新增或修改接口，保留原有自定义 HTTP 方法。可以修改请求参数、响应、状态、标签、开放状态和 Markdown。支持预览草稿、放弃更改和保存前的版本校验 |
| [成员管理](docs/members.png) | 区分项目成员与分组成员。按授权搜索并添加成员、调整角色、切换邮件通知和确认移除。个人分组不开放成员管理 |
| [设置](docs/settings.png) | 修改基本信息、环境、Tag 和分组自定义字段。涉及请求头、全局变量或敏感地址的环境只能在此重命名。请求配置、令牌、全局 Mock 脚本及数据导入导出可从「更多设置」前往原站 |
| [窄窗口](docs/small.png) | 自动适配浅色和深色模式，窄窗口按条展示接口与编辑入口 |

- 切换预览和编辑会保留当前草稿。返回列表会保留筛选条件。项目 Wiki 支持预览、编辑和首次创建。
- 编辑 JSON Schema 时，常规结构可直接调整基础类型、必需和备注。涉及重复键、特殊数字或转义时使用源码编辑。超过 3,000 个节点或 50 层时请查看完整源码。
- 富文本使用安全的 HTML 子集展示，图片显示占位，原图可在原站查看。仅有 HTML 的文档会保留原文，主动转换为 Markdown 后只保留文字和基础格式。工作台保存接口时需主动勾选消息通知。
- 保存冲突时，先核对版本再合并。写入结果不明确时请刷新核对，避免重复提交。

## MCP 权限和调用记录

DBX 的「设置 → MCP → 能力」需授权 YApi、相应工具和连接。工作台右上角的「AI/MCP · 权限设置」进一步限制**当前连接**。默认允许 6 个查询工具，新增接口、编辑接口、保存 Wiki 这 3 个写入工具需逐项开启。只读连接禁止写入。关闭后再次启用时恢复为仅查询。

成员管理、分类变更和项目设置只在工作台提供。插件的「调用记录」最多保留最近 200 条已进入权限检查的 MCP 调用，记录工具、时间、结果、权限版本和适用的项目或接口 ID。不会记录密码、接口正文或参数值。

## 在 MCP 中使用

可以直接说「列出 YApi 的分组，找到 示例分组 下的项目，搜索退款接口，给我请求参数和返回示例」。编辑已有接口时，可说「把退款接口的正文补上退款原因说明，保留已有请求头和响应示例」。

使用 DBX 的通用 MCP 入口时，用 `dbx_plugin_list` 查找 `com.ux168.yapi`，用 `dbx_plugin_tools` 获取参数，用 `dbx_plugin_call` 执行。配置多条可用连接时，按 DBX 工具提示选择连接。

| 操作 | 工具 | 用法 |
| --- | --- | --- |
| 查找分组与项目 | `list_groups`、`list_projects` | 获取可见分组，再传 `group_id` 获取该分组的项目。不传时使用连接的默认分组 |
| 查看接口分类 | `list_categories` | 按项目 ID 获取分类 |
| 搜索接口 | `list_interfaces` | 用 `project_id` 指定项目，可加 `catid`、`keyword`、`page` 和 `limit` |
| 阅读接口 | `get_interface` | 传入 `project_id` 和接口 `id`，返回正文、请求、响应、版本标识和原文链接 |
| 新增接口 | `create_interface` | 必填 `project_id`、`catid`、`title`、`method` 和 `path`，可同时提交 Markdown、参数及响应 |
| 编辑接口 | `update_interface` | 传入 `project_id`、`id` 和要修改的字段。数组字段整体替换 |
| 阅读或编写项目 Wiki | `get_project_wiki`、`save_project_wiki` | 按 `project_id` 读写，每个项目一篇。保存时传入完整 `markdown` |

接口和 Wiki 详情都包含 `revision`。MCP 编辑时可在 `expected_revision` 中带回这个值。保存前如果读到更新版本，插件会提示重新读取并合并。工作台会自动带上该值。

## 构建与验证

在 `yapi` 目录下运行。需要 Python 3、Go 1.22 或以上、本仓库 `zentao/backend/sdk/dbxpluginsdk` 下的 DBX Go SDK，以及用于界面测试的 Node.js 和 Playwright。以下示例适用于 Apple 芯片 Mac。

```sh
(cd backend && go vet ./... && go test -race -count=1 ./...)
python3 package.py
(cd dist && shasum -a 256 -c SHA256SUMS)
python3 -B tests/roundtrip.py dist/com.ux168.yapi-0.2.0-darwin-arm64.dbxp
node tests/document.cjs
node tests/ui.cjs dist/com.ux168.yapi-0.2.0-darwin-arm64.dbxp
UI_ENGINE=webkit node tests/ui.cjs dist/com.ux168.yapi-0.2.0-darwin-arm64.dbxp
```

`package.py` 交叉构建两个平台的安装包，校验原生二进制架构和包内文件摘要。回归脚本仅访问本地模拟服务，权限数据写入临时目录。`tests/ui.cjs` 从安装包提取工作台和后端，通过模拟 DBX 宿主连接，设置 `SCREEN_DIR=docs` 可更新截图。可用 `CHROMIUM_PATH` 或 `WEBKIT_PATH` 指定浏览器路径。在 Windows x64 上验证时请改用对应安装包。
