package app

import (
	"encoding/json"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"

	"zentao/backend/internal/zentao"
)

func schema(properties map[string]any, required ...string) map[string]any {
	result := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		result["required"] = required
	}
	return result
}

func intProp(description string, minimum, maximum int) map[string]any {
	property := map[string]any{"type": "integer", "description": description}
	if minimum != 0 {
		property["minimum"] = minimum
	}
	if maximum != 0 {
		property["maximum"] = maximum
	}
	return property
}

func strProp(description string, values ...string) map[string]any {
	property := map[string]any{"type": "string", "description": description}
	if len(values) > 0 {
		property["enum"] = values
	}
	return property
}

func toolDefinitions() []map[string]any {
	tools := []map[string]any{
		{
			"name":        "get_current_user",
			"description": "返回当前禅道连接登录的用户。",
			"inputSchema": schema(map[string]any{}),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_products",
			"description": "分页列出禅道产品。",
			"inputSchema": schema(map[string]any{
				"status":   strProp("产品状态", "noclosed", "all", "closed"),
				"page":     intProp("页码，从 1 开始", 1, 0),
				"pageSize": intProp("每页条数，最大 100", 1, 100),
			}),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_modules",
			"description": "列出一个产品下的 Bug 模块树。",
			"inputSchema": schema(map[string]any{
				"productId": intProp("产品 ID", 1, 0),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_bugs",
			"description": "按产品分页查询 Bug，可选页签与模块筛选。",
			"inputSchema": schema(map[string]any{
				"productId":  intProp("产品 ID", 1, 0),
				"browseType": strProp("页签类型", "all", "unclosed", "unconfirmed", "unresolved", "toclosed", "assigntome", "openedbyme", "resolvedbyme"),
				"moduleId":   intProp("模块 ID，传了它等价于 byModule", 0, 0),
				"page":       intProp("页码，从 1 开始", 1, 0),
				"pageSize":   intProp("每页条数，最大 100", 1, 100),
				"orderBy":    strProp("排序，例如 id_desc、severity_asc"),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "get_bug",
			"description": "获取一个 Bug 的详情、历史和模块路径。",
			"inputSchema": schema(map[string]any{
				"bugId": intProp("Bug ID", 1, 0),
			}, "bugId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_testtasks",
			"description": "按产品分页列出测试单。",
			"inputSchema": schema(map[string]any{
				"productId": intProp("产品 ID", 1, 0),
				"scope":     strProp("范围", "local", "all"),
				"status":    strProp("状态", "totalStatus", "wait", "doing", "blocked", "done"),
				"page":      intProp("页码，从 1 开始", 1, 0),
				"pageSize":  intProp("每页条数，最大 100", 1, 100),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_my_testtasks",
			"description": "列出指派（负责人）给我的测试单，来自禅道「我的地盘 → 我的版本」，跨全部产品。scope=open 为未完成，done 为已完成。",
			"inputSchema": schema(map[string]any{
				"scope":    strProp("范围", "open", "done"),
				"page":     intProp("页码，从 1 开始", 1, 0),
				"pageSize": intProp("每页条数，最大 100", 1, 100),
				"recTotal": intProp("总条数（翻页时回传）", 0, 0),
			}),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "get_testtask",
			"description": "获取一个测试单的详情、关联需求与关联 Bug。",
			"inputSchema": schema(map[string]any{
				"taskId": intProp("测试单 ID", 1, 0),
			}, "taskId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_testtask_cases",
			"description": "列出一个测试单关联的用例执行记录；未关联用例时返回空列表。",
			"inputSchema": schema(map[string]any{
				"taskId":     intProp("测试单 ID", 1, 0),
				"browseType": strProp("视图", "all", "byModule"),
				"page":       intProp("页码，从 1 开始", 1, 0),
				"pageSize":   intProp("每页条数，最大 100", 1, 100),
			}, "taskId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_stories",
			"description": "按产品分页列出需求（Story），支持页签与模块筛选。",
			"inputSchema": schema(map[string]any{
				"productId":  intProp("产品 ID", 1, 0),
				"browseType": strProp("页签类型", "unclosed", "allstory", "draftstory", "activestory", "changedstory", "willclose", "closedstory", "unplan", "assignedtome", "openedbyme", "reviewedbyme", "closedbyme"),
				"moduleId":   intProp("模块 ID，传了它等价于 byModule", 0, 0),
				"orderBy":    strProp("排序，例如 id_desc、pri_asc"),
				"page":       intProp("页码，从 1 开始", 1, 0),
				"pageSize":   intProp("每页条数，最大 100", 1, 100),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_projects",
			"description": "列出禅道的项目/迭代（用于按迭代筛选需求）。",
			"inputSchema": schema(map[string]any{}),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_project_stories",
			"description": "列出某个迭代下的需求，可再按产品过滤；返回任务数/Bug 数。",
			"inputSchema": schema(map[string]any{
				"projectId": intProp("迭代 ID", 1, 0),
				"productId": intProp("产品 ID（可选，按产品过滤）", 0, 0),
				"moduleId":  intProp("模块 ID（可选）", 0, 0),
				"orderBy":   strProp("排序，例如 order_desc、id_asc"),
				"page":      intProp("页码，从 1 开始", 1, 0),
				"pageSize":  intProp("每页条数，最大 100", 1, 100),
			}, "projectId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_story_modules",
			"description": "列出一个产品的需求模块树（与 Bug 模块树不同）。",
			"inputSchema": schema(map[string]any{
				"productId": intProp("产品 ID", 1, 0),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "get_story",
			"description": "获取一个需求的详情：描述、验收标准、关联 Bug、历史与模块路径。",
			"inputSchema": schema(map[string]any{
				"storyId": intProp("需求 ID", 1, 0),
			}, "storyId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_builds",
			"description": "列出产品的版本；给了 projectId 就只返回该迭代的版本。",
			"inputSchema": schema(map[string]any{
				"productId": intProp("产品 ID", 1, 0),
				"projectId": intProp("迭代 ID（可选，用于按迭代过滤）", 0, 0),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_tasks",
			"description": "列出一个迭代下的任务，用于填 Bug 的相关任务。",
			"inputSchema": schema(map[string]any{
				"projectId": intProp("迭代 ID", 1, 0),
			}, "projectId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "list_users",
			"description": "列出账号到姓名的映射，用于把 assignedTo 渲染成人名。",
			"inputSchema": schema(map[string]any{
				"productId": intProp("产品 ID（可选，默认取第一个可访问产品）", 0, 0),
			}),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "get_bug_form_options",
			"description": "返回新建 Bug 表单的枚举：类型、严重程度、优先级、模块、迭代、操作系统（含 osByType：类型→操作系统的对应）、浏览器、相关需求（需求最多返回 200 条）。",
			"inputSchema": schema(map[string]any{
				"productId": intProp("产品 ID", 1, 0),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "get_testtask_form_options",
			"description": "返回提交测试表单的枚举：迭代、版本、负责人、优先级。",
			"inputSchema": schema(map[string]any{
				"productId": intProp("产品 ID", 1, 0),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "export_bugs",
			"description": "按筛选导出 Bug 为 CSV 文本（最多 1000 条），适合让 AI 汇总或落盘。",
			"inputSchema": schema(map[string]any{
				"productId":  intProp("产品 ID", 1, 0),
				"browseType": strProp("页签类型", "all", "unclosed", "unconfirmed", "unresolved", "toclosed", "assigntome", "openedbyme", "resolvedbyme"),
				"moduleId":   intProp("模块 ID", 0, 0),
				"limit":      intProp("最多导出条数，默认 500，上限 1000", 1, 1000),
			}, "productId"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "search_bugs",
			"description": "全文搜索 Bug（可搜标题/内容），返回命中的 Bug 列表。",
			"inputSchema": schema(map[string]any{
				"keyword":  map[string]any{"type": "string", "description": "搜索关键字"},
				"page":     intProp("页码，从 1 开始", 1, 0),
				"recTotal": intProp("总条数（翻页时回传）", 0, 0),
			}, "keyword"),
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "create_bug",
			"description": "在指定产品下新建 Bug（写操作）。type 取值来自 bug/create/options；os 可省略，会按 type 推导。",
			"inputSchema": schema(map[string]any{
				"productId":   intProp("产品 ID", 1, 0),
				"title":       map[string]any{"type": "string", "description": "Bug 标题"},
				"severity":    intProp("严重程度 0-4", 0, 4),
				"pri":         intProp("优先级 0-4", 0, 4),
				"type":        map[string]any{"type": "string", "description": "Bug 类型，取自产品的类型枚举"},
				"steps":       map[string]any{"type": "string", "description": "复现步骤"},
				"moduleId":    intProp("模块 ID（必填）", 1, 0),
				"projectId":   intProp("所属迭代/项目 ID（必填）", 1, 0),
				"assignedTo":  map[string]any{"type": "string", "description": "指派给（账号）"},
				"openedBuild": map[string]any{"type": "string", "description": "影响版本（必填，如 trunk 或版本 ID）"},
				"deadline":    map[string]any{"type": "string", "description": "截止日期 YYYY-MM-DD"},
				"os":          map[string]any{"type": "string", "description": "操作系统；留空时按 type 自动推导（如 config → 10.安装部署）"},
				"browser":     map[string]any{"type": "string", "description": "浏览器"},
				"keywords":    map[string]any{"type": "string", "description": "关键词"},
				"storyId":     intProp("相关需求 ID", 0, 0),
				"taskId":      intProp("相关任务 ID", 0, 0),
			}, "productId", "title", "severity", "pri", "type", "steps", "moduleId", "projectId", "openedBuild"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "edit_bug",
			"description": "编辑 Bug。只传需要修改的字段，其余保留禅道编辑表单中的值。",
			"inputSchema": schema(map[string]any{
				"bugId":      intProp("Bug ID", 1, 0),
				"productId":  intProp("产品 ID", 1, 0),
				"moduleId":   intProp("模块 ID", 0, 0),
				"projectId":  intProp("项目/迭代 ID", 0, 0),
				"title":      map[string]any{"type": "string", "description": "标题"},
				"severity":   intProp("严重程度 0-4", 0, 4),
				"pri":        intProp("优先级 0-4", 0, 4),
				"type":       map[string]any{"type": "string", "description": "Bug 类型"},
				"status":     strProp("状态", "active", "resolved", "closed"),
				"steps":      map[string]any{"type": "string", "description": "复现步骤"},
				"assignedTo": map[string]any{"type": "string", "description": "指派给"},
				"os":         map[string]any{"type": "string", "description": "操作系统；留空时按 type 自动推导"},
				"browser":    map[string]any{"type": "string", "description": "浏览器"},
				"keywords":   map[string]any{"type": "string", "description": "关键词"},
				"comment":    map[string]any{"type": "string", "description": "修改备注"},
				"resolution": map[string]any{"type": "string", "description": "解决方案（保持原值时传原值）"},
			}, "bugId"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "confirm_bug",
			"description": "确认一个 Bug（写操作）。",
			"inputSchema": schema(map[string]any{
				"bugId":      intProp("Bug ID", 1, 0),
				"comment":    map[string]any{"type": "string", "description": "备注"},
				"assignedTo": map[string]any{"type": "string", "description": "指派给"},
			}, "bugId"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "resolve_bug",
			"description": "解决 Bug（写操作）。",
			"inputSchema": schema(map[string]any{
				"assignedTo":    map[string]any{"description": "指派人（账号）", "type": "string"},
				"bugId":         map[string]any{"description": "Bug ID", "minimum": 1, "type": "integer"},
				"comment":       map[string]any{"description": "备注", "type": "string"},
				"duplicateBug":  map[string]any{"description": "重复的 Bug ID（resolution=duplicate 时必填）", "type": "integer"},
				"reason":        map[string]any{"description": "备注中的原因", "type": "string"},
				"resolution":    map[string]any{"default": "fixed", "description": "解决方案", "enum": []string{"bydesign", "duplicate", "external", "fixed", "notrepro", "postponed", "willnotfix"}, "type": "string"},
				"resolvedBuild": map[string]any{"default": "trunk", "description": "解决版本，默认主干", "type": "string"},
				"resolvedDate":  map[string]any{"description": "解决日期 YYYY-MM-DD，默认今天", "type": "string"},
				"solution":      map[string]any{"description": "备注中的解决方法", "type": "string"},
				"typeLabel":     map[string]any{"description": "备注中的类型", "type": "string"},
			}, "bugId"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "close_bug",
			"description": "关闭 Bug（写操作）。",
			"inputSchema": schema(map[string]any{
				"bugId":   intProp("Bug ID", 1, 0),
				"comment": map[string]any{"type": "string", "description": "备注"},
			}, "bugId"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "assign_bug",
			"description": "指派 Bug 给某个人（写操作）。",
			"inputSchema": schema(map[string]any{
				"bugId":      intProp("Bug ID", 1, 0),
				"assignedTo": map[string]any{"type": "string", "description": "指派给（账号）"},
				"comment":    map[string]any{"type": "string", "description": "备注"},
			}, "bugId", "assignedTo"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "start_testtask",
			"description": "开始一个测试单（写操作）。",
			"inputSchema": schema(map[string]any{
				"taskId":  intProp("测试单 ID", 1, 0),
				"comment": map[string]any{"type": "string", "description": "备注"},
			}, "taskId"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "block_testtask",
			"description": "阻塞一个测试单（写操作，必须填写原因）。",
			"inputSchema": schema(map[string]any{
				"taskId":  intProp("测试单 ID", 1, 0),
				"comment": map[string]any{"type": "string", "description": "阻塞原因"},
			}, "taskId", "comment"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "create_testtask",
			"description": "为产品提交一个测试单（写操作）。需要迭代、版本、名称、起止日期。",
			"inputSchema": schema(map[string]any{
				"productId": intProp("产品 ID", 1, 0),
				"projectId": intProp("所属迭代 ID", 1, 0),
				"buildId":   intProp("版本 ID", 1, 0),
				"name":      map[string]any{"type": "string", "description": "测试单名称"},
				"begin":     map[string]any{"type": "string", "description": "开始日期 YYYY-MM-DD"},
				"end":       map[string]any{"type": "string", "description": "结束日期 YYYY-MM-DD"},
				"owner":     map[string]any{"type": "string", "description": "负责人账号"},
				"pri":       intProp("优先级 0-4", 0, 4),
				"desc":      map[string]any{"type": "string", "description": "版本描述"},
			}, "productId", "projectId", "buildId", "name", "begin", "end", "owner"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "edit_testtask",
			"description": "编辑测试单。只传需要修改的字段，其余保留禅道编辑表单中的值。",
			"inputSchema": schema(map[string]any{
				"taskId":    intProp("测试单 ID", 1, 0),
				"productId": intProp("产品 ID", 1, 0),
				"projectId": intProp("所属迭代 ID", 1, 0),
				"buildId":   intProp("版本 ID", 1, 0),
				"name":      map[string]any{"type": "string", "description": "测试单名称"},
				"begin":     map[string]any{"type": "string", "description": "开始日期"},
				"end":       map[string]any{"type": "string", "description": "结束日期"},
				"owner":     map[string]any{"type": "string", "description": "负责人账号"},
				"pri":       intProp("优先级 0-4", 0, 4),
				"status":    strProp("状态", "wait", "doing", "done", "blocked"),
				"desc":      map[string]any{"type": "string", "description": "版本描述"},
			}, "taskId"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "activate_testtask",
			"description": "重新激活一个已完成/已关闭的测试单（写操作）。",
			"inputSchema": schema(map[string]any{
				"taskId":  intProp("测试单 ID", 1, 0),
				"comment": map[string]any{"type": "string", "description": "备注"},
			}, "taskId"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
		{
			"name":        "close_testtask",
			"description": "关闭一个测试单（写操作）。",
			"inputSchema": schema(map[string]any{
				"taskId":  intProp("测试单 ID", 1, 0),
				"comment": map[string]any{"type": "string", "description": "备注"},
			}, "taskId"),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true},
		},
	}
	id, index, text := map[string]any{"type": "integer", "minimum": 1}, map[string]any{"type": "integer", "minimum": 0}, map[string]any{"type": "string"}
	extras := []struct {
		name, description string
		properties        map[string]any
		required          []string
	}{
		{"create_build", "在指定产品和迭代下创建版本。", map[string]any{"projectId": id, "productId": id, "name": text, "builder": text, "date": map[string]any{"type": "string", "format": "date"}, "description": text}, []string{"projectId", "productId", "name", "builder", "date"}},
		{"link_build_stories", "将指定需求关联到一个版本。", map[string]any{"buildId": id, "storyIds": map[string]any{"type": "array", "items": id, "minItems": 1, "uniqueItems": true}}, []string{"buildId", "storyIds"}},
		{"get_story_form_options", "获取该产品和迭代下创建需求所需的选项。", map[string]any{"productId": id, "projectId": id}, []string{"productId", "projectId"}},
		{"create_story", "在产品和迭代中创建需求。按真实表单选择模块、计划及评审方式。", map[string]any{"productId": id, "projectId": id, "moduleId": index, "planId": index, "title": text, "description": text, "acceptance": text, "priority": map[string]any{"type": "integer", "minimum": 1, "maximum": 4}, "noReview": map[string]any{"type": "boolean"}, "reviewer": text}, []string{"productId", "projectId", "moduleId", "planId", "title", "noReview"}},
	}
	for _, t := range extras {
		shape := schema(t.properties, t.required...)
		shape["additionalProperties"] = false
		tools = append(tools, map[string]any{"name": t.name, "description": t.description, "inputSchema": shape,
			"annotations": map[string]any{"readOnlyHint": !isWriteTool(t.name), "destructiveHint": isWriteTool(t.name)}})
	}
	return tools
}

func (h *Handler) mcpTools() map[string]any {
	return map[string]any{"tools": toolDefinitions()}
}

type mcpCallParams struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Lifecycle json.RawMessage `json:"lifecycle"`
}

var mcpRoutes = map[string]string{
	"get_current_user": "zentao/me", "list_products": "zentao/products", "list_modules": "zentao/modules",
	"list_bugs": "zentao/bugs", "get_bug": "zentao/bug", "list_testtasks": "zentao/testtasks", "list_my_testtasks": "zentao/my-testtasks",
	"get_testtask": "zentao/testtask", "list_testtask_cases": "zentao/testtask/cases", "list_stories": "zentao/stories",
	"list_projects": "zentao/projects", "list_project_stories": "zentao/project/stories", "list_story_modules": "zentao/story/modules",
	"get_story": "zentao/story", "list_builds": "zentao/builds", "list_tasks": "zentao/tasks", "list_users": "zentao/users",
	"get_bug_form_options": "zentao/bug/create/options", "get_testtask_form_options": "zentao/testtask/form-options",
	"export_bugs": "zentao/bugs/export", "search_bugs": "zentao/search", "create_bug": "zentao/bug/create", "edit_bug": "zentao/bug/edit",
	"confirm_bug": "zentao/bug/confirm", "resolve_bug": "zentao/bug/resolve", "close_bug": "zentao/bug/close", "assign_bug": "zentao/bug/assign",
	"start_testtask": "zentao/testtask/start", "block_testtask": "zentao/testtask/block", "create_testtask": "zentao/testtask/create",
	"edit_testtask": "zentao/testtask/edit", "activate_testtask": "zentao/testtask/activate", "close_testtask": "zentao/testtask/close",
	"create_build": "zentao/build/create", "link_build_stories": "zentao/build/link-stories", "get_story_form_options": "zentao/story/form-options",
	"create_story": "zentao/story/create",
}

func (h *Handler) mcpCall(params json.RawMessage) (any, *dbxpluginsdk.PluginError) {
	var request mcpCallParams
	if err := json.Unmarshal(params, &request); err != nil {
		return toolError("MCP 调用参数无法解析"), nil
	}
	if mcpRoutes[request.Tool] == "" {
		return toolError("未知 MCP 工具"), nil
	}
	payload, err := decodeConnection(request.Lifecycle)
	if err != nil {
		return toolError(err.Message), nil
	}
	id := payload.Connection.ID
	result := h.runMCP(request, id, payload.config().ReadOnly)
	success := result["isError"] == false
	if err := appendAudit(id, request.Tool, success); err != nil && success {
		result["content"] = append(result["content"].([]map[string]any), map[string]any{"type": "text", "text": "本次调用的记录未能保存。"})
	}
	return result, nil
}

func (h *Handler) runMCP(request mcpCallParams, id string, readOnly bool) map[string]any {
	if readOnly && isWriteTool(request.Tool) {
		return toolError("forbidden: 当前连接为只读模式，未授权此 MCP 工具")
	}
	policy, perr := withPolicy(id, nil)
	if perr != nil {
		return toolError(perr.Message)
	}
	if !policy.permits(request.Tool, readOnly) {
		return toolError("当前连接未授权此 MCP 工具")
	}
	args := map[string]any{}
	if len(request.Arguments) > 0 && (json.Unmarshal(request.Arguments, &args) != nil || args == nil) {
		return toolError("工具参数必须是对象")
	}
	for _, key := range []string{"connection", "connectionId", "lifecycle", "session_cookie", "connection_secrets"} {
		if _, exists := args[key]; exists {
			return toolError("工具参数无权指定连接")
		}
	}
	session, perr := h.sessionForLifecycle(request.Lifecycle)
	if perr != nil {
		return toolError(perr.Message)
	}
	policy, perr = withPolicy(id, nil)
	if perr != nil {
		return toolError(perr.Message)
	}
	if !policy.permits(request.Tool, readOnly || session.Config.ReadOnly) {
		return toolError("当前连接未授权此 MCP 工具")
	}
	method := mcpRoutes[request.Tool]
	switch request.Tool {
	case "list_builds":
		if intValue(args["productId"]) > 0 && intValue(args["projectId"]) > 0 {
			method = "zentao/project/builds"
		}
	case "search_bugs":
		args["type"] = "bug"
	case "list_bugs", "list_products", "list_testtasks", "list_project_stories", "list_stories", "list_testtask_cases":
		args["pageSize"] = boundedPageSize(args["pageSize"], session.Config.PageSize)
	case "export_bugs":
		if n := intValue(args["limit"]); n <= 0 || n > 1000 {
			args["limit"] = 500
		}
	case "resolve_bug":
		if _, exists := args["resolution"]; !exists {
			args["resolution"] = "fixed"
		}
		if _, exists := args["resolvedBuild"]; !exists && args["resolution"] == "fixed" {
			args["resolvedBuild"] = "trunk"
		}
		if stringValue(args["comment"]) == "" {
			args["comment"] = "类型：" + stringValue(args["typeLabel"]) + "\n原因：" + stringValue(args["reason"]) + "\n解决：" + stringValue(args["solution"])
		}
	}
	var value any
	if isWriteTool(request.Tool) {
		value, perr = h.writeRPCForSession(method, args, session)
	} else {
		value, perr = h.readRPCForSession(method, args, session)
	}
	if perr != nil {
		return toolError(perr.Message)
	}
	// Keep external export_bugs output compatible with existing MCP clients.
	if request.Tool == "export_bugs" {
		if result, ok := value.(map[string]any); ok {
			value = map[string]any{"csv": result["csv"]}
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return toolError("upstream_error: 结果无法序列化")
	}
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(encoded)}}, "isError": false}
}

func toolError(message string) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": message}},
		"isError": true,
	}
}

func boundedPageSize(value any, fallback int) int {
	size := intValue(value)
	if size <= 0 {
		size = fallback
	}
	if size <= 0 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return size
}

func isWriteTool(name string) bool { return writeToolset[name] != "" }

func (h *Handler) sessionForLifecycle(lifecycle json.RawMessage) (*zentao.Session, *dbxpluginsdk.PluginError) {
	if len(lifecycle) == 0 || string(lifecycle) == "null" {
		return nil, authRequired("缺少连接信息，无法建立禅道会话")
	}
	var payload connectionPayload
	if err := json.Unmarshal(lifecycle, &payload); err != nil {
		return nil, invalidParams("lifecycle 无法解析")
	}
	if payload.Connection.ID == "" {
		return nil, invalidParams("lifecycle 缺少 connection.id")
	}
	cfg := payload.config()
	lock := h.connectionMutex(payload.Connection.ID)
	lock.Lock()
	defer lock.Unlock()
	if session, ok := h.store.Get(payload.Connection.ID); ok {
		if session.Config == cfg {
			return session, nil
		}
		// Credentials or connection settings changed: rebuild, which also stops
		// the previous keep-alive goroutine through Store.Put.
	}
	client, err := zentao.NewClient(cfg)
	if err != nil {
		return nil, toPluginError(err)
	}
	user, err := loginWithTimeout(client, cfg.ConnectTimeout)
	if err != nil {
		return nil, toPluginError(err)
	}
	session := &zentao.Session{Client: client, Config: cfg, User: user}
	h.store.Put(payload.Connection.ID, session)
	return session, nil
}
