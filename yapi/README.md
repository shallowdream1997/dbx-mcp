# YApi 文档 · DBX MCP 插件

在 DBX 中浏览当前 YApi 账号可见的分组和项目，按分类或关键词查找接口，阅读请求和响应，编写接口文档和项目 Wiki。点击工作台的「保存到 YApi」或执行写入工具后，修改直接保存到 YApi。默认分组为[个人空间 769](https://sre-yapi.ux168.cn/group/769)。

## 安装与连接

适用于 DBX 0.6.79 及以上版本。[macOS Apple 芯片安装包](dist/com.ux168.yapi-0.1.1-darwin-arm64.dbxp) · [Windows x64 安装包](dist/com.ux168.yapi-0.1.1-windows-x64.dbxp) · [SHA-256 校验值](dist/SHA256SUMS)

1. 打开「插件中心 → 设置」。本地安装包为未签名开发包，在「第三方与开发者选项」中开启「允许安装未签名开发包」，点击「安装 .dbxp」并选择对应平台的文件。
2. 新建 **YApi** 连接，保留默认分组地址，填写 YApi 邮箱和密码。点击「测试连接」，成功后保存并打开。勾选 DBX 的「只读」会同时限制工作台和 MCP 写入。已有连接升级后继续使用。
3. 在左侧按分组选择项目，再选择接口分类。中间列出接口，点击后在右侧阅读请求、响应和正文。「接口文档」支持搜索、新增和编辑。「项目 Wiki」打开当前项目的 Wiki，首次保存即创建。
4. 要在外部 MCP 客户端中使用，打开 DBX 的「设置 → MCP → 能力」，授权 **YApi** 插件、所需工具和该连接。读文档使用读取权限，新增和编辑需要写入权限，并受当前 YApi 账号的项目权限约束。[DBX 插件与 MCP 说明](https://github.com/t8y2/dbx/blob/main/plugins/README.md)

## 在 MCP 中使用

可以直接说「列出 YApi 的分组，找到 PA业务 下的项目，搜索退款接口，给我请求参数和返回示例」。编辑已有接口时，可说「把退款接口的正文补上退款原因说明，保留已有请求头和响应示例」。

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

在仓库根目录运行以下命令。构建使用 Python 3、Go 1.22 或更高版本，以及仓库内的 DBX Go SDK。

```sh
python3 yapi/package.py
python3 yapi/tests/roundtrip.py yapi/dist/com.ux168.yapi-0.1.1-darwin-arm64.dbxp
```

回归脚本启动本地 YApi 测试服务，从安装包中提取可执行文件，验证 DBX 握手、连接生命周期、九个 MCP 工具、多个分组、只读限制和文档读写。在 Windows x64 上运行回归时，改用 Windows 安装包路径。
