package app

import (
	"context"
	"encoding/json"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"

	"zentao/backend/internal/zentao"
)

func forbidden(message string) *dbxpluginsdk.PluginError {
	return dbxpluginsdk.NewError(-32000, "forbidden: "+message)
}

func requiredID(values map[string]any, key string) (int, *dbxpluginsdk.PluginError) {
	id := intValue(values[key])
	if id <= 0 {
		return 0, invalidParams(key + " 必须是正整数")
	}
	return id, nil
}

func (h *Handler) writeRPC(method string, params json.RawMessage) (any, *dbxpluginsdk.PluginError) {
	var values map[string]any
	if err := json.Unmarshal(params, &values); err != nil {
		return nil, invalidParams("参数无法解析")
	}
	session, pluginErr := h.session(stringValue(values["connectionId"]))
	if pluginErr != nil {
		return nil, pluginErr
	}
	return h.writeRPCForSession(method, values, session)
}

func (h *Handler) writeRPCForSession(method string, values map[string]any, session *zentao.Session) (any, *dbxpluginsdk.PluginError) {
	if session.Config.ReadOnly {
		return nil, forbidden("只读模式已开启，写操作被拒绝")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	done, err := session.BeginWrite(ctx)
	if err != nil {
		return nil, toPluginError(err)
	}
	defer done()

	switch method {
	case "zentao/bug/create", "zentao/bug/edit", "zentao/bug/confirm", "zentao/bug/assign", "zentao/bug/resolve", "zentao/testtask/create", "zentao/testtask/edit":
		return rpcResult(session.VerifiedBugTask(ctx, method, values))
	case "zentao/story/create", "zentao/build/create", "zentao/build/link-stories":
		return rpcResult(session.ProjectOperation(ctx, method, values))
	case "zentao/bug/close":
		bugID, pe := requiredID(values, "bugId")
		if pe != nil {
			return nil, pe
		}
		return rpcResult(session.CloseBug(ctx, bugID, stringValue(values["comment"])))
	case "zentao/testtask/start":
		taskID, pe := requiredID(values, "taskId")
		if pe != nil {
			return nil, pe
		}
		return rpcResult(session.TestTaskState(ctx, taskID, "start", stringValue(values["comment"])))
	case "zentao/testtask/block":
		taskID, pe := requiredID(values, "taskId")
		if pe != nil {
			return nil, pe
		}
		return rpcResult(session.TestTaskState(ctx, taskID, "block", stringValue(values["comment"])))
	case "zentao/testtask/activate":
		taskID, pe := requiredID(values, "taskId")
		if pe != nil {
			return nil, pe
		}
		return rpcResult(session.TestTaskState(ctx, taskID, "activate", stringValue(values["comment"])))
	case "zentao/testtask/close":
		taskID, pe := requiredID(values, "taskId")
		if pe != nil {
			return nil, pe
		}
		return rpcResult(session.TestTaskState(ctx, taskID, "close", stringValue(values["comment"])))
	}
	return nil, dbxpluginsdk.MethodNotFound(method)
}

// intSlice 兼容 [1,2] / ["1","2"] / "1,2" 三种传法。
