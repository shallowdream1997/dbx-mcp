package zentao

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// envelopeJSON wraps an inner payload the way ZenTao does (double-encoded).
func envelopeJSON(inner string) string {
	encoded, _ := json.Marshal(inner)
	return `{"status":"success","data":` + string(encoded) + `,"md5":"x"}`
}

func myTasksServer(t *testing.T, seenPath *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profileBody())
			return
		}
		*seenPath = r.URL.Path
		io.WriteString(w, envelopeJSON(`{
			"tasks":[{"id":"501","name":"【前端】示例目录修订","status":"doing","owner":"fixture-user",
			          "begin":"2026-11-20","end":"2026-11-21","project":"82","build":"503",
			          "projectName":"示例迭代","buildName":"演示版本-目录页面"}],
			"users":{"fixture-user":"测试用户"},
			"pager":{"recTotal":8,"recPerPage":20,"pageTotal":1,"pageID":1}
		}`))
	}))
}

func myTasksSession(t *testing.T, serverURL string) *Session {
	t.Helper()
	client, err := NewClientFromURL(serverURL, Config{AuthMode: "cookie", SessionCookie: "sid"})
	if err != nil {
		t.Fatal(err)
	}
	return &Session{Client: client, Config: Config{AuthMode: "cookie", SessionCookie: "sid"}}
}

func TestMyTestTasksUsesMyView(t *testing.T) {
	var seen string
	server := myTasksServer(t, &seen)
	defer server.Close()

	page, err := myTasksSession(t, server.URL).MyTestTasks(context.Background(), "", 1, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if seen != "/my-testtask-wait-id_desc-0-20-1.json" {
		t.Fatalf("path = %s", seen)
	}
	if len(page.Items) != 1 || page.Items[0].ID != 501 {
		t.Fatalf("items = %+v", page.Items)
	}
	if page.Total != 8 {
		t.Fatalf("total = %d", page.Total)
	}
	if page.Users["fixture-user"] != "测试用户" {
		t.Fatalf("users = %v", page.Users)
	}
}

func TestMyTestTasksDoneView(t *testing.T) {
	var seen string
	server := myTasksServer(t, &seen)
	defer server.Close()

	if _, err := myTasksSession(t, server.URL).MyTestTasks(context.Background(), "done", 2, 50, 322); err != nil {
		t.Fatal(err)
	}
	if seen != "/my-testtask-done-id_desc-322-50-2.json" {
		t.Fatalf("path = %s", seen)
	}
}

func TestMyTestTasksRejectsUnknownScope(t *testing.T) {
	var seen string
	server := myTasksServer(t, &seen)
	defer server.Close()

	if _, err := myTasksSession(t, server.URL).MyTestTasks(context.Background(), "closed", 1, 20, 0); err == nil {
		t.Fatal("unknown scope must be rejected")
	}
	if seen != "" {
		t.Fatalf("no request expected, saw %s", seen)
	}
}

// 第 2 页缺 recTotal 时先取第 1 页拿总数，再请求目标页。
func TestMyTestTasksSecondPagePrefetchesTotal(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/my-profile.json" {
			io.WriteString(w, profileBody())
			return
		}
		paths = append(paths, r.URL.Path)
		io.WriteString(w, envelopeJSON(`{"tasks":[],"pager":{"recTotal":8,"recPerPage":20,"pageTotal":1,"pageID":1}}`))
	}))
	defer server.Close()

	if _, err := myTasksSession(t, server.URL).MyTestTasks(context.Background(), "open", 2, 20, 0); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 ||
		paths[0] != "/my-testtask-wait-id_desc-0-20-1.json" ||
		paths[1] != "/my-testtask-wait-id_desc-8-20-2.json" {
		t.Fatalf("paths = %v", paths)
	}
}
