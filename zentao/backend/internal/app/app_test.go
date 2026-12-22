package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"

	"zentao/backend/internal/zentao"
)

// 权限策略会落盘；测试统一放到临时目录，避免不同次运行互相影响。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "zentao-policy")
	if err == nil {
		os.Setenv("DBX_PLUGIN_DATA_DIR", dir)
	}
	code := m.Run()
	if dir != "" {
		os.RemoveAll(dir)
	}
	os.Exit(code)
}

var requestContext = dbxpluginsdk.RequestContext{}

func profilePage() string {
	return `{"status":"success","data":"{\"user\":{\"id\":\"410\",\"account\":\"qa\",\"realname\":\"QA\"}}"}`
}

// connectTo drives the real connection/connect lifecycle against an httptest
// server, so read tests also cover session establishment.
func connectTo(t *testing.T, handler *Handler, serverURL string) string {
	t.Helper()
	parsed, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	payload := fmt.Sprintf(`{
		"connection":{"id":"c1","host":%q,"port":%s,
			"external_config":{"scheme":"http","base_path":"","auth_mode":"cookie","request_timeout_secs":5,"read_only":true,"page_size":20},
			"connection_secrets":{"session_cookie":"test-sid"}},
		"runtime":{"host":%q,"port":%s}}`,
		parsed.Hostname(), parsed.Port(), parsed.Hostname(), parsed.Port())
	if _, pluginErr := handler.Handle(requestContext, "connection/connect", []byte(payload), nil); pluginErr != nil {
		t.Fatalf("connect: %+v", pluginErr)
	}
	return "c1"
}

// 连接表单没给 read_only 时按可写处理（连接默认关闭只读模式）。
func TestReadOnlyDefaultsToFalse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, profilePage())
	}))
	defer server.Close()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := New()
	payload := fmt.Sprintf(`{
		"connection":{"id":"c-default","host":%q,"port":%s,
			"external_config":{"scheme":"http","base_path":"","auth_mode":"cookie","request_timeout_secs":5,"page_size":20},
			"connection_secrets":{"session_cookie":"test-sid"}},
		"runtime":{"host":%q,"port":%s}}`,
		parsed.Hostname(), parsed.Port(), parsed.Hostname(), parsed.Port())
	if _, pluginErr := handler.Handle(requestContext, "connection/connect", []byte(payload), nil); pluginErr != nil {
		t.Fatalf("connect: %+v", pluginErr)
	}
	session, ok := handler.store.Get("c-default")
	if !ok {
		t.Fatal("session not stored")
	}
	if session.Config.ReadOnly {
		t.Fatal("read_only missing from config should default to false")
	}
}

func TestUnknownMethodReturnsMethodNotFound(t *testing.T) {
	_, pluginErr := New().Handle(requestContext, "nope/nope", json.RawMessage(`{}`), nil)
	if pluginErr == nil || pluginErr.Code != -32601 {
		t.Fatalf("want -32601, got %+v", pluginErr)
	}
}

func TestConnectThenDisconnect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, profilePage())
	}))
	defer server.Close()

	handler := New()
	connectTo(t, handler, server.URL)
	if _, ok := handler.store.Get("c1"); !ok {
		t.Fatal("session not stored")
	}
	if _, pluginErr := handler.Handle(requestContext, "connection/disconnect", []byte(`{"connection":{"id":"c1"}}`), nil); pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if _, ok := handler.store.Get("c1"); ok {
		t.Fatal("session not removed")
	}
}

func TestListBugsUsesPathInfo(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		gotPath = r.URL.Path
		io.WriteString(w, `{"status":"success","data":"{\"bugs\":[{\"id\":\"1\",\"title\":\"t\",\"severity\":\"3\",\"pri\":\"2\",\"status\":\"active\",\"password\":\"leak\"}],\"users\":{\"qa\":\"QA\"},\"pager\":{\"recTotal\":355,\"recPerPage\":20,\"pageTotal\":18,\"pageID\":1},\"productName\":\"DemoProduct\"}"}`)
	}))
	defer server.Close()

	handler := New()
	connectionID := connectTo(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/bugs",
		[]byte(`{"connectionId":"`+connectionID+`","productId":16,"browseType":"all","page":1,"pageSize":20}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if gotPath != "/bug-browse-16-0-all-0-id_desc-0-20-1.json" {
		t.Fatalf("path=%s", gotPath)
	}
	encodedValue, _ := json.Marshal(value)
	var result zentao.ListResult[zentao.Bug]
	if err := json.Unmarshal(encodedValue, &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 355 || len(result.Items) != 1 || result.Items[0].Severity != 3 {
		t.Fatalf("%+v", result)
	}
	encoded := encodedValue
	if strings.Contains(string(encoded), "leak") {
		t.Fatalf("leaked password: %s", encoded)
	}
}

func TestListBugsRejectsInjection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, profilePage())
	}))
	defer server.Close()
	handler := New()
	connectTo(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/bugs", []byte(`{"connectionId":"c1","productId":"1-2"}`), nil)
	if pluginErr == nil || !strings.Contains(pluginErr.Message, "invalid_params") {
		t.Fatalf("%+v", pluginErr)
	}
}

func TestMissingSessionIsAuthRequired(t *testing.T) {
	_, pluginErr := New().Handle(requestContext, "zentao/products", []byte(`{"connectionId":"ghost"}`), nil)
	if pluginErr == nil || !strings.Contains(pluginErr.Message, "auth_required") {
		t.Fatalf("%+v", pluginErr)
	}
}

func TestTestTasksPath(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		gotPath = r.URL.Path
		io.WriteString(w, `{"status":"success","data":"{\"tasks\":{\"16253\":{\"id\":\"16253\",\"name\":\"V1\"}},\"pager\":{\"recTotal\":8,\"recPerPage\":20,\"pageTotal\":1,\"pageID\":1},\"productName\":\"DemoProduct\"}"}`)
	}))
	defer server.Close()

	handler := New()
	connectionID := connectTo(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/testtasks",
		[]byte(`{"connectionId":"`+connectionID+`","productId":16,"scope":"local","status":"totalStatus","page":1,"pageSize":20}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if gotPath != "/testtask-browse-16-0-local,totalStatus-id_desc-0-20-1.json" {
		t.Fatalf("path=%s", gotPath)
	}
	result := value.(zentao.ListResult[zentao.TestTask])
	if result.Total != 8 || len(result.Items) != 1 {
		t.Fatalf("%+v", result)
	}
}

func TestListBugsResponseIsTrimmed(t *testing.T) {
	rawBugs := make([]map[string]any, 0, 100)
	for index := 0; index < 100; index++ {
		rawBugs = append(rawBugs, map[string]any{
			"id": strconv.Itoa(index + 1), "title": "title", "severity": "3", "pri": "2",
			"status": "active", "steps": "<p>step</p>", "assignedTo": "qa", "openedBy": "qa",
			"openedDate": "2026-11-20 10:00:00", "extra": strings.Repeat("x", 200),
		})
	}
	inner, _ := json.Marshal(map[string]any{
		"bugs":  rawBugs,
		"users": map[string]string{},
		"pager": map[string]int{"recTotal": 100, "recPerPage": 100, "pageTotal": 1, "pageID": 1},
	})
	envelope, _ := json.Marshal(map[string]any{"status": "success", "data": string(inner)})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		w.Write(envelope)
	}))
	defer server.Close()

	handler := New()
	connectionID := connectTo(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/bugs",
		[]byte(`{"connectionId":"`+connectionID+`","productId":16,"browseType":"all","page":1,"pageSize":100}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	encoded, _ := json.Marshal(value)
	if len(encoded) > 100_000 {
		t.Fatalf("response too large: %d bytes", len(encoded))
	}
	if strings.Contains(string(encoded), "extra") {
		t.Fatal("unknown field leaked")
	}
}

func TestMCPToolsAreStaticAndReadOnly(t *testing.T) {
	value, pluginErr := New().Handle(requestContext, "mcp/tools", []byte(`{}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	payload := value.(map[string]any)
	tools := payload["tools"].([]map[string]any)

	// The manifest declares which tools exist and whether each is read or write;
	// compare against it so adding a tool only means editing the manifest.
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "zentao-plugin", "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest struct {
		Contributions []struct {
			Type  string `json:"type"`
			Tools map[string]struct {
				Access string `json:"access"`
			} `json:"tools"`
		} `json:"contributions"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	declared := map[string]string{}
	for _, contribution := range manifest.Contributions {
		for name, tool := range contribution.Tools {
			declared[name] = tool.Access
		}
	}
	if len(declared) == 0 {
		t.Fatal("manifest declares no mcp tools")
	}
	if len(tools) != len(declared) {
		t.Fatalf("served %d tools, manifest declares %d", len(tools), len(declared))
	}
	readOnly, write := 0, 0
	for _, tool := range tools {
		name := tool["name"].(string)
		access, ok := declared[name]
		if !ok {
			t.Fatalf("tool %q is not declared in the manifest", name)
		}
		annotations := tool["annotations"].(map[string]any)
		isRead := annotations["readOnlyHint"] == true
		if (access == "read") != isRead {
			t.Fatalf("tool %q access=%s but readOnlyHint=%v", name, access, isRead)
		}
		if isRead {
			readOnly++
		} else {
			write++
		}
	}
	if readOnly == 0 || write == 0 {
		t.Fatalf("readOnly=%d write=%d", readOnly, write)
	}
}

func TestMCPCallReturnsCallToolResult(t *testing.T) {
	t.Setenv("DBX_PLUGIN_DATA_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		io.WriteString(w, `{"status":"success","data":"{\"products\":{\"16\":\"DemoProduct\"},\"productStats\":[{\"id\":\"16\",\"code\":\"pa\",\"status\":\"normal\"}],\"pager\":{\"recTotal\":1,\"recPerPage\":20,\"pageTotal\":1,\"pageID\":1}}"}`)
	}))
	defer server.Close()

	parsed, _ := url.Parse(server.URL)
	lifecycle := fmt.Sprintf(`{"connection":{"id":"c1","host":%q,"port":%s,"external_config":{"scheme":"http","base_path":"","auth_mode":"cookie"},"connection_secrets":{"session_cookie":"test-sid"}},"runtime":{"host":%q,"port":%s}}`,
		parsed.Hostname(), parsed.Port(), parsed.Hostname(), parsed.Port())
	params := `{"tool":"list_products","arguments":{},"lifecycle":` + lifecycle + `}`

	value, pluginErr := New().Handle(requestContext, "mcp/call", []byte(params), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	result := value.(map[string]any)
	content := result["content"].([]map[string]any)
	if result["isError"] != false || len(content) != 1 {
		t.Fatalf("%+v", result)
	}
	var products zentao.ListResult[zentao.Product]
	if err := json.Unmarshal([]byte(content[0]["text"].(string)), &products); err != nil {
		t.Fatal(err)
	}
	if products.Total != 1 || len(products.Items) != 1 {
		t.Fatalf("%+v", products)
	}
}

func TestModuleIDIsValidated(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "bug-browse-") {
			io.WriteString(w, `{"status":"success","data":{"bugs":[],"pager":{"recTotal":0}}}`)
			return
		}
		io.WriteString(w, profilePage())
	}))
	defer server.Close()
	handler := New()
	connectTo(t, handler, server.URL)

	for _, bad := range []string{`"1-2"`, `"../x"`, `-1`, `"abc"`} {
		_, pluginErr := handler.Handle(requestContext, "zentao/bugs",
			[]byte(`{"connectionId":"c1","productId":16,"browseType":"all","moduleId":`+bad+`}`), nil)
		if pluginErr == nil || !strings.Contains(pluginErr.Message, "invalid_params") {
			t.Fatalf("moduleId %s accepted: %+v", bad, pluginErr)
		}
	}
	if _, pluginErr := handler.Handle(requestContext, "zentao/bugs",
		[]byte(`{"connectionId":"c1","productId":16,"browseType":"all","moduleId":0}`), nil); pluginErr != nil {
		t.Fatalf("moduleId 0 should mean no filter: %+v", pluginErr)
	}
}

func TestKeepAliveZeroDisables(t *testing.T) {
	var payload connectionPayload
	if err := json.Unmarshal([]byte(`{"connection":{"id":"c1","host":"h","port":443,
		"external_config":{"base_path":"/pro","keep_alive_secs":0}}}`), &payload); err != nil {
		t.Fatal(err)
	}
	if got := payload.config().KeepAliveInterval; got != 0 {
		t.Fatalf("want disabled, got %v", got)
	}
	var missing connectionPayload
	if err := json.Unmarshal([]byte(`{"connection":{"id":"c1","host":"h","port":443,
		"external_config":{"base_path":"/pro"}}}`), &missing); err != nil {
		t.Fatal(err)
	}
	if got := missing.config().KeepAliveInterval; got != 5*time.Minute {
		t.Fatalf("want default 5m, got %v", got)
	}
}

func TestProductsPage2PrefetchesTotal(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		paths = append(paths, r.URL.Path)
		io.WriteString(w, `{"status":"success","data":"{\"products\":{\"16\":\"PA\"},\"productStats\":[{\"id\":\"16\"}],\"pager\":{\"recTotal\":40,\"recPerPage\":20,\"pageTotal\":2,\"pageID\":2}}"}`)
	}))
	defer server.Close()
	handler := New()
	connectTo(t, handler, server.URL)
	if _, pluginErr := handler.Handle(requestContext, "zentao/products",
		[]byte(`{"connectionId":"c1","page":2,"pageSize":20}`), nil); pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if len(paths) != 2 || paths[0] != "/product-all-0-0-noclosed-order_desc-0-20-1.json" || paths[1] != "/product-all-0-0-noclosed-order_desc-40-20-2.json" {
		t.Fatalf("%v", paths)
	}
}

func TestCaseRunsPathAndPrefetch(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		paths = append(paths, r.URL.Path)
		io.WriteString(w, `{"status":"success","data":"{\"runs\":[],\"pager\":{\"recTotal\":0,\"recPerPage\":20,\"pageTotal\":0,\"pageID\":2}}"}`)
	}))
	defer server.Close()
	handler := New()
	connectTo(t, handler, server.URL)
	if _, pluginErr := handler.Handle(requestContext, "zentao/testtask/cases",
		[]byte(`{"connectionId":"c1","taskId":16253,"page":2,"pageSize":20}`), nil); pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if len(paths) != 2 || paths[0] != "/testtask-cases-16253-all-0-id_desc-0-20-1.json" || paths[1] != "/testtask-cases-16253-all-0-id_desc-0-20-2.json" {
		t.Fatalf("%v", paths)
	}
}

func TestMCPRefreshesChangedCookie(t *testing.T) {
	var cookies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookies = append(cookies, r.Header.Get("Cookie"))
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		io.WriteString(w, `{"status":"success","data":"{\"products\":{\"16\":\"PA\"},\"productStats\":[{\"id\":\"16\"}],\"pager\":{\"recTotal\":1,\"recPerPage\":20,\"pageTotal\":1,\"pageID\":1}}"}`)
	}))
	defer server.Close()
	parsed, _ := url.Parse(server.URL)
	lifecycle := func(cookie string) string {
		return fmt.Sprintf(`{"connection":{"id":"c1","host":%q,"port":%s,"external_config":{"scheme":"http","base_path":"","auth_mode":"cookie"},"connection_secrets":{"session_cookie":%q}},"runtime":{"host":%q,"port":%s}}`,
			parsed.Hostname(), parsed.Port(), cookie, parsed.Hostname(), parsed.Port())
	}
	handler := New()
	connectTo(t, handler, server.URL)
	if _, pluginErr := handler.Handle(requestContext, "mcp/call",
		[]byte(`{"tool":"list_products","arguments":{},"lifecycle":`+lifecycle("fresh-cookie")+`}`), nil); pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	last := cookies[len(cookies)-1]
	if !strings.Contains(last, "fresh-cookie") {
		t.Fatalf("stale cookie used: %s", last)
	}
}

func TestDefaultProductFromQAWorkspace(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/my-profile.json":
			io.WriteString(w, profilePage())
		case "/qa.html":
			io.WriteString(w, `<a href="#" onclick="showSearchMenu('product', '16', 'qa', 'index', '')">PA</a>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := New()
	connectTo(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/default-product", []byte(`{"connectionId":"c1"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if got := value.(map[string]any)["productId"]; got != 16 {
		t.Fatalf("want 16, got %v", got)
	}
}

func TestDefaultProductFallsBackToFirstProduct(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/my-profile.json":
			io.WriteString(w, profilePage())
		case r.URL.Path == "/qa.html":
			http.NotFound(w, r)
		case strings.HasPrefix(r.URL.Path, "/product-all-"):
			io.WriteString(w, `{"status":"success","data":"{\"products\":{\"7\":\"first\"},\"productStats\":[{\"id\":\"7\"}],\"pager\":{\"recTotal\":1,\"recPerPage\":1,\"pageTotal\":1,\"pageID\":1}}"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := New()
	connectTo(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/default-product", []byte(`{"connectionId":"c1"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if got := value.(map[string]any)["productId"]; got != 7 {
		t.Fatalf("want 7, got %v", got)
	}
}

func TestBugListCarriesUserNames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		io.WriteString(w, `{"status":"success","data":"{\"bugs\":[{\"id\":\"1\",\"title\":\"t\",\"assignedTo\":\"ganjianfei\"}],\"users\":{\"ganjianfei\":\"甘建飞\"},\"pager\":{\"recTotal\":1,\"recPerPage\":20,\"pageTotal\":1,\"pageID\":1}}"}`)
	}))
	defer server.Close()
	handler := New()
	connectionID := connectTo(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/bugs",
		[]byte(`{"connectionId":"`+connectionID+`","productId":16,"browseType":"all"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	encodedValue, _ := json.Marshal(value)
	var result zentao.ListResult[zentao.Bug]
	if err := json.Unmarshal(encodedValue, &result); err != nil {
		t.Fatal(err)
	}
	if result.Users["ganjianfei"] != "甘建飞" {
		t.Fatalf("%+v", result.Users)
	}
}

func connectWritable(t *testing.T, handler *Handler, serverURL string) string {
	t.Helper()
	parsed, _ := url.Parse(serverURL)
	payload := fmt.Sprintf(`{
		"connection":{"id":"w1","host":%q,"port":%s,
			"external_config":{"scheme":"http","base_path":"","auth_mode":"cookie","request_timeout_secs":5,"read_only":false},
			"connection_secrets":{"session_cookie":"test-sid"}},
		"runtime":{"host":%q,"port":%s}}`,
		parsed.Hostname(), parsed.Port(), parsed.Hostname(), parsed.Port())
	if _, pluginErr := handler.Handle(requestContext, "connection/connect", []byte(payload), nil); pluginErr != nil {
		t.Fatalf("connect: %+v", pluginErr)
	}
	return "w1"
}

func TestWriteRejectedInReadOnlyMode(t *testing.T) {
	var posts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
		}
		io.WriteString(w, profilePage())
	}))
	defer server.Close()
	handler := New()
	connectionID := connectTo(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/bug/close",
		[]byte(`{"connectionId":"`+connectionID+`","bugId":1,"comment":"x"}`), nil)
	if pluginErr == nil || !strings.Contains(pluginErr.Message, "forbidden") {
		t.Fatalf("%+v", pluginErr)
	}
	if posts != 0 {
		t.Fatalf("read-only still posted %d times", posts)
	}
}

func TestCreateBugPostsForm(t *testing.T) {
	server, trace := businessFormServer("bug", 24999, "bug-create-16-0-2752.html", "product module project title severity pri type steps os openedBuild[]")
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/bug/create", []byte(`{
		"connectionId":"`+connectionID+`","productId":16,"title":"新 Bug","severity":3,"pri":2,
		"type":"codeerror","steps":"步骤","moduleId":2752,"projectId":1421,"os":"codeerr","openedBuild":"trunk"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	result := value.(map[string]any)
	if result["ok"] != true || result["bugId"] != 24999 {
		t.Fatalf("%+v", result)
	}
	path, query, form := trace.path, trace.query, trace.values.Encode()
	if path != "/bug-create-16-0-2752.html" || query != "onlyBody=yes" {
		t.Fatalf("path=%s query=%s", path, query)
	}
	for _, want := range []string{"product=16", "module=2752", "project=1421", "severity=3", "pri=2", "type=codeerror", "openedBuild%5B%5D=trunk", "title=%E6%96%B0+Bug"} {
		if !strings.Contains(form, want) {
			t.Fatalf("form missing %s: %s", want, form)
		}
	}
}

func TestResolveValidatesResolution(t *testing.T) {
	var posts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
		}
		io.WriteString(w, profilePage())
	}))
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/bug/resolve",
		[]byte(`{"connectionId":"`+connectionID+`","bugId":1,"resolution":"nope","resolvedBuild":"trunk"}`), nil)
	if pluginErr == nil || !strings.Contains(pluginErr.Message, "invalid_params") {
		t.Fatalf("%+v", pluginErr)
	}
	if posts != 0 {
		t.Fatal("invalid resolution still posted")
	}
}

func TestBlockRequiresComment(t *testing.T) {
	handler := New()
	connectionID := connectWritable(t, handler, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, profilePage())
	})).URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/testtask/block",
		[]byte(`{"connectionId":"`+connectionID+`","taskId":1,"comment":""}`), nil)
	if pluginErr == nil || !strings.Contains(pluginErr.Message, "invalid_params") {
		t.Fatalf("%+v", pluginErr)
	}
}

func TestWriteFailureSurfacesMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		io.WriteString(w, `{"result":"fail","message":"必须有备注"}`)
	}))
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/bug/close",
		[]byte(`{"connectionId":"`+connectionID+`","bugId":1,"comment":""}`), nil)
	if pluginErr == nil || !strings.Contains(pluginErr.Message, "必须有备注") {
		t.Fatalf("%+v", pluginErr)
	}
}

func TestMCPWriteHonoursReadOnly(t *testing.T) {
	t.Setenv("DBX_PLUGIN_DATA_DIR", t.TempDir())
	var posts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
			io.WriteString(w, `{"result":"success","locate":"/pro/bug-view-1.html"}`)
			return
		}
		io.WriteString(w, profilePage())
	}))
	defer server.Close()
	parsed, _ := url.Parse(server.URL)
	lifecycle := func(readOnly bool) string {
		return fmt.Sprintf(`{"connection":{"id":"m1","host":%q,"port":%s,"external_config":{"scheme":"http","base_path":"","auth_mode":"cookie","read_only":%t},"connection_secrets":{"session_cookie":"test-sid"}},"runtime":{"host":%q,"port":%s}}`,
			parsed.Hostname(), parsed.Port(), readOnly, parsed.Hostname(), parsed.Port())
	}
	handler := New()
	params := `{"tool":"close_bug","arguments":{"bugId":1,"comment":"x"},"lifecycle":` + lifecycle(true) + `}`
	value, pluginErr := handler.Handle(requestContext, "mcp/call", []byte(params), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	result := value.(map[string]any)
	if result["isError"] != true || !strings.Contains(result["content"].([]map[string]any)[0]["text"].(string), "forbidden") {
		t.Fatalf("%+v", result)
	}
	if posts != 0 {
		t.Fatalf("read-only MCP write posted %d times", posts)
	}

	// 先用可写连接建立会话，再按连接授权写工具（默认策略只放行只读工具）。
	params = `{"tool":"close_bug","arguments":{"bugId":1,"comment":"x"},"lifecycle":` + lifecycle(false) + `}`
	value, pluginErr = handler.Handle(requestContext, "mcp/call", []byte(params), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if result, ok := value.(map[string]any); !ok || result["isError"] != true {
		t.Fatalf("未授权时应返回错误: %+v", value)
	}
	if _, pluginErr := handler.Handle(requestContext, "connection/connect", []byte(lifecycle(false)), nil); pluginErr != nil {
		t.Fatal(pluginErr)
	}
	if _, pluginErr := handler.Handle(requestContext, "mcp/settings/set",
		[]byte(`{"connectionId":"m1","enabled":true,"allowedTools":["close_bug"],"revision":0}`), nil); pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	value, pluginErr = handler.Handle(requestContext, "mcp/call", []byte(params), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	result = value.(map[string]any)
	if result["isError"] != false || posts != 1 {
		t.Fatalf("%+v posts=%d", result, posts)
	}
}

func TestCreateTestTaskPostsForm(t *testing.T) {
	server, trace := businessFormServer("testtask", 16233, "testtask-create-0-1432.html", "product project build name begin end owner pri")
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/testtask/create", []byte(`{
		"connectionId":"`+connectionID+`","productId":16,"projectId":1432,"buildId":19057,
		"name":"V1 回归","begin":"2026-12-01","end":"2026-12-10","owner":"fixture-user","pri":2}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	path := trace.path
	if path != "/testtask-create-0-1432.html" {
		t.Fatalf("path=%s", path)
	}
	form := trace.values.Encode()
	for _, want := range []string{"product=16", "project=1432", "build=19057", "name=V1+%E5%9B%9E%E5%BD%92", "begin=2026-12-01", "end=2026-12-10"} {
		if !strings.Contains(form, want) {
			t.Fatalf("form missing %s: %s", want, form)
		}
	}
}

func TestEditTestTaskPostsForm(t *testing.T) {
	server, trace := businessFormServer("testtask", 16233, "testtask-edit-16233.html", "project build name begin end status owner pri")
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/testtask/edit", []byte(`{
		"connectionId":"`+connectionID+`","taskId":16233,"productId":16,"projectId":1432,"buildId":19037,
		"name":"改名","begin":"2026-11-30","end":"2026-12-01","status":"done","owner":"fixture-user","pri":1}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	path := trace.path
	if path != "/testtask-edit-16233.html" {
		t.Fatalf("path=%s", path)
	}
}

func TestHTMLAlertIsFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		io.WriteString(w, `<html><script>alert('『名称』不能为空。\n『版本』不能为空。\n');</script></html>`)
	}))
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/testtask/close",
		[]byte(`{"connectionId":"`+connectionID+`","taskId":1,"comment":""}`), nil)
	if pluginErr == nil || !strings.Contains(pluginErr.Message, "名称") {
		t.Fatalf("%+v", pluginErr)
	}
}

func TestSearchPostsWords(t *testing.T) {
	var path, form string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		path = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		form = string(body)
		io.WriteString(w, `{"status":"success","data":"{\"results\":{\"1\":{\"objectType\":\"bug\",\"objectID\":\"24353\",\"title\":\"<span>fitment</span> 问题\"}},\"pager\":{\"recTotal\":149,\"recPerPage\":10,\"pageTotal\":15,\"pageID\":1}}"}`)
	}))
	defer server.Close()
	handler := New()
	connectionID := connectTo(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/search",
		[]byte(`{"connectionId":"`+connectionID+`","keyword":"fitment"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if path != "/search-index.json" || !strings.Contains(form, "words=fitment") || !strings.Contains(form, "type=bug") {
		t.Fatalf("path=%s form=%s", path, form)
	}
	result := value.(zentao.ListResult[zentao.SearchItem])
	if result.Total != 149 || len(result.Items) != 1 || result.Items[0].ID != 24353 {
		t.Fatalf("%+v", result)
	}
	if strings.Contains(result.Items[0].Title, "<span>") {
		t.Fatalf("title not stripped: %q", result.Items[0].Title)
	}
}

func TestExportBugsCSV(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profilePage())
			return
		}
		io.WriteString(w, `{"status":"success","data":"{\"bugs\":[{\"id\":\"1\",\"title\":\"a,b\",\"severity\":\"3\",\"pri\":\"2\",\"status\":\"active\"},{\"id\":\"2\",\"title\":\"plain\",\"severity\":\"1\",\"status\":\"closed\"}],\"pager\":{\"recTotal\":2,\"recPerPage\":100,\"pageTotal\":1,\"pageID\":1}}"}`)
	}))
	defer server.Close()
	handler := New()
	connectionID := connectTo(t, handler, server.URL)
	value, pluginErr := handler.Handle(requestContext, "zentao/bugs/export",
		[]byte(`{"connectionId":"`+connectionID+`","productId":16,"browseType":"all"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	csv := value.(map[string]any)["csv"].(string)
	if !strings.Contains(csv, "ID,标题") || !strings.Contains(csv, `"a,b"`) || !strings.Contains(csv, "plain") {
		t.Fatalf("csv=%q", csv)
	}
}

func TestEditBugPostsForm(t *testing.T) {
	server, trace := businessFormServer("bug", 24392, "bug-edit-24392.html", "module project title severity pri type status steps")
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/bug/edit", []byte(`{
		"connectionId":"`+connectionID+`","bugId":24392,"productId":16,"moduleId":8383,"projectId":1421,
		"title":"新标题","severity":3,"pri":2,"type":"codeerror","status":"closed","steps":"步骤"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	path := trace.path
	if path != "/bug-edit-24392.html" {
		t.Fatalf("path=%s", path)
	}
	form := trace.values.Encode()
	for _, want := range []string{"title=%E6%96%B0%E6%A0%87%E9%A2%98", "module=8383", "project=1421", "status=closed"} {
		if !strings.Contains(form, want) {
			t.Fatalf("form missing %s: %s", want, form)
		}
	}
}

func TestConfirmBugPostsForm(t *testing.T) {
	server, trace := businessFormServer("bug", 1, "bug-confirmBug-1.html", "assignedTo comment type pri mailto[]")
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/bug/confirm",
		[]byte(`{"connectionId":"`+connectionID+`","bugId":1,"comment":"ok"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	path := trace.path
	if path != "/bug-confirmBug-1.html" {
		t.Fatalf("path=%s", path)
	}
}

func TestCreateBugRequiresOSAndBuild(t *testing.T) {
	server, trace := businessFormServer("bug", 123, "bug-create-16-0-8383.html", "product project module title severity pri type steps os openedBuild[]")
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	base := `{"connectionId":"` + connectionID + `","productId":16,"title":"t","severity":3,"pri":2,"type":"codeerror","steps":"s","moduleId":8383,"projectId":1421`
	// A type the instance does not know cannot supply os, so the write is refused.
	unknownType := strings.Replace(base, `"type":"codeerror"`, `"type":"brand_new_type"`, 1)
	if _, pluginErr := handler.Handle(requestContext, "zentao/bug/create", []byte(unknownType+`,"openedBuild":"trunk"}`), nil); pluginErr == nil || !strings.Contains(pluginErr.Message, "os") {
		t.Fatalf("undeducible os not rejected: %+v", pluginErr)
	}
	if _, pluginErr := handler.Handle(requestContext, "zentao/bug/create", []byte(base+`,"os":"codeerr"}`), nil); pluginErr == nil || !strings.Contains(pluginErr.Message, "openedBuild") {
		t.Fatalf("missing openedBuild not rejected: %+v", pluginErr)
	}
	if trace.posts != 0 {
		t.Fatalf("invalid create posted %d times", trace.posts)
	}
	// With a known type, os is derived and the create goes through.
	if _, pluginErr := handler.Handle(requestContext, "zentao/bug/create", []byte(base+`,"openedBuild":"trunk"}`), nil); pluginErr != nil {
		t.Fatalf("derived os rejected: %+v", pluginErr)
	}
	if trace.posts != 1 || trace.values.Get("os") != "codeerr" {
		t.Fatalf("posts=%d os=%q, want 1 and codeerr", trace.posts, trace.values.Get("os"))
	}
}

func TestResolveDefaultsToTrunk(t *testing.T) {
	server, trace := businessFormServer("bug", 1, "bug-resolve-1.html", "resolution resolvedBuild")
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/bug/resolve",
		[]byte(`{"connectionId":"`+connectionID+`","bugId":1,"resolution":"fixed"}`), nil)
	if pluginErr != nil {
		t.Fatalf("%+v", pluginErr)
	}
	if trace.posts != 1 || trace.values.Get("resolvedBuild") != "trunk" {
		t.Fatal("missing build must default to trunk")
	}
}

func TestCreateTestTaskRequiresOwner(t *testing.T) {
	server, trace := businessFormServer("testtask", 1, "testtask-create-0-1441.html", "product project build name begin end owner")
	defer server.Close()
	handler := New()
	connectionID := connectWritable(t, handler, server.URL)
	_, pluginErr := handler.Handle(requestContext, "zentao/testtask/create",
		[]byte(`{"connectionId":"`+connectionID+`","productId":16,"projectId":1441,"buildId":19037,"name":"x","begin":"2026-12-01","end":"2026-12-02"}`), nil)
	if pluginErr == nil || !strings.Contains(pluginErr.Message, "owner") {
		t.Fatalf("%+v", pluginErr)
	}
	if trace.posts != 0 {
		t.Fatal("missing owner still posted")
	}
}
