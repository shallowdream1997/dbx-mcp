package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"

	sdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

type session struct {
	sync.Mutex
	client *client
}

type handler struct{ sessions sync.Map }

func (h *handler) session(id string) *session {
	s, _ := h.sessions.LoadOrStore(id, &session{})
	return s.(*session)
}

func result(external bool, v any, err error) (any, *sdk.PluginError) {
	if external && err == nil {
		var data []byte
		data, err = json.Marshal(v)
		v = object{"content": []object{{"type": "text", "text": string(data)}}, "isError": false}
	}
	if err == nil {
		// Leave room for the SDK's JSON-RPC envelope.
		data, marshalErr := json.Marshal(v)
		if marshalErr != nil || len(data) > (8<<20)-4096 {
			err = errors.New("文档超过 DBX 单次返回大小限制，请在 YApi 网页打开")
		}
	}
	if err == nil {
		return v, nil
	}
	if external {
		return object{"content": []object{{"type": "text", "text": err.Error()}}, "isError": true}, nil
	}
	return nil, sdk.NewError(-32000, err.Error())
}

func (h *handler) Handle(_ sdk.RequestContext, method string, raw json.RawMessage, _ *sdk.Emitter) (any, *sdk.PluginError) {
	if method == "mcp/tools" {
		return discovery(), nil
	}
	var p object
	if len(raw) != 0 {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&p); err != nil {
			return nil, sdk.NewError(-32602, "请求参数应为对象")
		}
	}
	external := method == "mcp/call"
	conn := record(p["connection"])
	if external {
		conn = record(record(p["lifecycle"])["connection"])
	}
	id := stringValue(conn["id"])
	if id == "" {
		id = stringValue(p["connectionId"])
	}
	if method == "connection/test" || method == "connection/connect" {
		cfg, err := configuration(conn)
		if err != nil {
			return result(false, nil, err)
		}
		c := newClient(cfg)
		if method == "connection/connect" && id == "" {
			return result(false, nil, errors.New("缺少 DBX 连接 ID"))
		}
		var s *session
		if method == "connection/connect" {
			s = h.session(id)
			s.Lock()
			defer s.Unlock()
			s.client = nil
		}
		if err := c.login(); err != nil {
			return result(false, nil, err)
		}
		if _, err := c.projects(cfg.group, ""); err != nil {
			return result(false, nil, err)
		}
		if s != nil {
			s.client = c
		}
		return object{"success": true, "message": "已连接 YApi 分组"}, nil
	}
	if method == "connection/disconnect" {
		if v, ok := h.sessions.LoadAndDelete(id); ok {
			s := v.(*session)
			s.Lock()
			s.client = nil
			s.Unlock()
		}
		return object{"success": true}, nil
	}
	name := strings.TrimPrefix(method, "yapi/")
	args := p
	if external {
		name, args = stringValue(p["tool"]), record(p["arguments"])
	} else if name == method {
		return nil, sdk.MethodNotFound(method)
	} else {
		delete(args, "connectionId")
	}
	t := findTool(name)
	if t == nil {
		return result(external, nil, errors.New("未知 YApi 工具"))
	}
	if err := validateObject(t.fields, t.required, args); err != nil {
		return result(external, nil, err)
	}
	if id == "" {
		return result(external, nil, errors.New("请从 DBX 的 YApi 连接打开"))
	}
	s := h.session(id)
	s.Lock()
	defer s.Unlock()
	if external {
		cfg, err := configuration(conn)
		if err != nil {
			return result(true, nil, err)
		}
		if s.client == nil || s.client.cfg != cfg {
			s.client = nil
			c := newClient(cfg)
			if err := c.login(); err != nil {
				return result(true, nil, err)
			}
			s.client = c
		}
	}
	if s.client == nil {
		return result(external, nil, errors.New("请先在 DBX 中打开 YApi 连接"))
	}
	v, err := s.client.run(t, args)
	return result(external, v, err)
}

func main() {
	server := sdk.NewServer(sdk.Metadata{
		ID: "com.ux168.yapi", Version: "0.1.1", Capabilities: []string{"connections", "mcp"},
	}, &handler{})
	if err := server.Serve(); err != nil {
		log.Fatal(err)
	}
}
