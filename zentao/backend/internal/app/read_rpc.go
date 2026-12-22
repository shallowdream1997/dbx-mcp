package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"

	"zentao/backend/internal/zentao"
)

func rpcResult[T any](value T, err error) (any, *dbxpluginsdk.PluginError) {
	if err != nil {
		return nil, toPluginError(err)
	}
	return value, nil
}

func (h *Handler) readRPC(method string, params json.RawMessage) (any, *dbxpluginsdk.PluginError) {
	var values map[string]any
	if err := json.Unmarshal(params, &values); err != nil {
		return nil, invalidParams("参数无法解析")
	}
	session, pluginErr := h.session(stringValue(values["connectionId"]))
	if pluginErr != nil {
		return nil, pluginErr
	}
	return h.readRPCForSession(method, values, session)
}

func (h *Handler) readRPCForSession(method string, values map[string]any, session *zentao.Session) (any, *dbxpluginsdk.PluginError) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pageSize := intValue(values["pageSize"])
	if pageSize <= 0 {
		pageSize = session.Config.PageSize
	}

	switch method {
	case "zentao/me":
		user, err := session.Me(ctx)
		if err != nil {
			return nil, toPluginError(err)
		}
		return map[string]any{"user": user, "readOnly": session.Config.ReadOnly, "baseUrl": session.Config.BaseURL()}, nil
	case "zentao/default-product":
		productID, err := session.DefaultProduct(ctx)
		if err != nil {
			return nil, toPluginError(err)
		}
		return map[string]any{"productId": productID}, nil
	case "zentao/products":
		return rpcResult(session.Products(ctx, stringValue(values["status"]), intValue(values["page"]), pageSize, intValue(values["recTotal"])))
	case "zentao/tasks":
		return rpcResult(session.Tasks(ctx, intValue(values["projectId"]), intValue(values["taskId"])))
	case "zentao/builds":
		return rpcResult(session.Builds(ctx, intValue(values["productId"]), intValue(values["projectId"])))
	case "zentao/testtask/form-options":
		productID, pluginErr := optionalID(values, "productId")
		if pluginErr != nil {
			return nil, pluginErr
		}
		return rpcResult(session.TestTaskFormOptions(ctx, productID))
	case "zentao/bug/create/options":
		productID, pluginErr := optionalID(values, "productId")
		if pluginErr != nil {
			return nil, pluginErr
		}
		return rpcResult(session.BugFormOptions(ctx, productID))
	case "zentao/modules":
		productID, pluginErr := optionalID(values, "productId")
		if pluginErr != nil {
			return nil, pluginErr
		}
		return rpcResult(session.Modules(ctx, productID))
	case "zentao/bugs", "zentao/bug":
		return rpcResult(session.VerifiedBugTask(ctx, method, values))
	case "zentao/search":
		return rpcResult(session.Search(ctx, stringValue(values["keyword"]), stringValue(values["type"]), intValue(values["page"]), intValue(values["recTotal"])))
	case "zentao/bugs/export":
		csv, err := session.ExportBugsCSV(ctx, zentao.BugQuery{
			ProductID:  intValue(values["productId"]),
			BrowseType: stringValue(values["browseType"]),
			ModuleID:   intValue(values["moduleId"]),
			OrderBy:    stringValue(values["orderBy"]),
		}, intValue(values["limit"]))
		if err != nil {
			return nil, toPluginError(err)
		}
		return map[string]any{"csv": csv, "filename": fmt.Sprintf("zentao-bugs-%d-%s.csv", intValue(values["productId"]), time.Now().Format("20060102-150405"))}, nil
	case "zentao/stories":
		moduleID, pluginErr := optionalID(values, "moduleId")
		if pluginErr != nil {
			return nil, pluginErr
		}
		return rpcResult(session.Stories(ctx, zentao.StoryQuery{
			ProductID:  intValue(values["productId"]),
			BrowseType: stringValue(values["browseType"]),
			ModuleID:   moduleID,
			OrderBy:    stringValue(values["orderBy"]),
			Page:       intValue(values["page"]),
			PageSize:   pageSize,
			RecTotal:   intValue(values["recTotal"]),
		}))
	case "zentao/projects":
		return rpcResult(session.Projects(ctx))
	case "zentao/project/stories":
		moduleID, pluginErr := optionalID(values, "moduleId")
		if pluginErr != nil {
			return nil, pluginErr
		}
		return rpcResult(session.ProjectStories(ctx, zentao.ProjectStoryQuery{
			ProjectID:  intValue(values["projectId"]),
			ProductID:  intValue(values["productId"]),
			ModuleID:   moduleID,
			BrowseType: stringValue(values["browseType"]),
			OrderBy:    stringValue(values["orderBy"]),
			Page:       intValue(values["page"]),
			PageSize:   pageSize,
			RecTotal:   intValue(values["recTotal"]),
		}))
	case "zentao/story/modules":
		productID, pluginErr := optionalID(values, "productId")
		if pluginErr != nil {
			return nil, pluginErr
		}
		return rpcResult(session.StoryModules(ctx, productID))
	case "zentao/story":
		return rpcResult(session.Story(ctx, intValue(values["storyId"])))
	case "zentao/testtasks":
		return rpcResult(session.TestTasks(ctx, zentao.TaskQuery{
			ProductID: intValue(values["productId"]),
			Scope:     stringValue(values["scope"]),
			Status:    stringValue(values["status"]),
			OrderBy:   stringValue(values["orderBy"]),
			Page:      intValue(values["page"]),
			PageSize:  pageSize,
			RecTotal:  intValue(values["recTotal"]),
		}))
	case "zentao/file":
		encoded, contentType, err := session.FetchFile(ctx, stringValue(values["path"]))
		if err != nil {
			return nil, toPluginError(err)
		}
		return map[string]any{"dataUrl": "data:" + contentType + ";base64," + encoded}, nil
	case "zentao/project/builds", "zentao/story/form-options":
		return rpcResult(session.ProjectOperation(ctx, method, values))
	case "zentao/my-testtasks":
		return rpcResult(session.MyTestTasks(ctx, stringValue(values["scope"]), intValue(values["page"]), pageSize, intValue(values["recTotal"])))
	case "zentao/testtask":
		return rpcResult(session.TestTask(ctx, intValue(values["taskId"])))
	case "zentao/testtask/cases":
		return rpcResult(session.CaseRuns(ctx, zentao.CaseQuery{
			TaskID:     intValue(values["taskId"]),
			BrowseType: stringValue(values["browseType"]),
			OrderBy:    stringValue(values["orderBy"]),
			Page:       intValue(values["page"]),
			PageSize:   pageSize,
			RecTotal:   intValue(values["recTotal"]),
		}))
	case "zentao/users":
		productID, pluginErr := optionalID(values, "productId")
		if pluginErr != nil {
			return nil, pluginErr
		}
		return rpcResult(session.Users(ctx, productID))
	}
	return nil, dbxpluginsdk.MethodNotFound(method)
}
