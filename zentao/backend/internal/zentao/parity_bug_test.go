package zentao

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestVerifiedConfirmPreservesOriginalFieldsAndChecksExpectedAssignee(t *testing.T) {
	posts := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/pro/bug-view-123.json":
			bug := map[string]any{"id": "123", "title": "test", "status": "active", "type": "codeerror", "pri": "2", "mailto": "one,two", "assignedTo": "tester", "confirmed": posts}
			data, _ := json.Marshal(map[string]any{"bug": bug})
			json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": string(data)})
		case r.URL.Path == "/pro/bug-confirmBug-123.html" && r.Method == "GET":
			fmt.Fprint(w, `<form><input name="assignedTo"><input name="type"><input name="pri"><input name="mailto[]"><input name="uid" value="keep"></form>`)
		case r.URL.Path == "/pro/bug-confirmBug-123.html" && r.Method == "POST":
			posts++
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("type") != "codeerror" || r.Form.Get("pri") != "2" || r.Form.Get("uid") != "keep" || r.Form.Get("assignedTo") != "tester" || !reflect.DeepEqual(r.Form["mailto[]"], []string{"one", "two"}) {
				t.Errorf("confirmation form lost fields: %v", r.Form)
			}
			fmt.Fprint(w, "<script>parent.location.reload()</script>")
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	c, err := NewClientFromURL(server.URL+"/pro", Config{})
	if err != nil {
		t.Fatal(err)
	}
	session := Session{Client: c}
	input := map[string]any{"bugId": 123, "expectedAssignedTo": "other"}
	if _, err := session.VerifiedBugTask(context.Background(), "zentao/bug/confirm", input); err == nil || posts != 0 {
		t.Fatalf("assignee mismatch posted: %v", err)
	}
	input["expectedAssignedTo"] = "tester"
	if _, err := session.VerifiedBugTask(context.Background(), "zentao/bug/confirm", input); err != nil || posts != 1 {
		t.Fatalf("confirmed transition: posts %d, err %v", posts, err)
	}
	if _, err := session.VerifiedBugTask(context.Background(), "zentao/bug/confirm", input); err == nil || posts != 1 {
		t.Fatalf("confirmed twice: %d", posts)
	}
}

func TestVerifiedTaskCreateRejectsAmbiguousDuplicateTitle(t *testing.T) {
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "testtask-browse"):
			tasks := []any{map[string]any{"id": "12", "name": "test"}}
			if posts > 0 {
				tasks = append(tasks, map[string]any{"id": "15", "name": "test"}, map[string]any{"id": "16", "name": "test"})
			}
			json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"tasks": tasks}})
		case r.URL.Path == "/pro/testtask-create-0-8.html" && r.Method == "GET":
			fmt.Fprint(w, `<form><input name="product"><input name="project"><input name="build"><input name="name"><input name="begin"><input name="end"></form>`)
		case r.Method == "POST":
			posts++
			fmt.Fprint(w, `{"result":"success","locate":"/pro/project-build-8.html"}`)
		default:
			t.Errorf("unexpected %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := NewClientFromURL(server.URL+"/pro", Config{})
	if err != nil {
		t.Fatal(err)
	}
	session := Session{Client: c}
	_, err = session.VerifiedBugTask(context.Background(), "zentao/testtask/create", map[string]any{"name": "test", "projectId": 8, "productId": 16, "buildId": 9, "begin": "2026-12-03", "end": "2026-12-04"})
	if err == nil || posts != 1 || !strings.Contains(err.Error(), "无法唯一") {
		t.Fatalf("duplicate match: posts=%d err=%v", posts, err)
	}
}

func TestVerifyNewCommentsAndRichText(t *testing.T) {
	history := func(items ...any) map[string]any { return map[string]any{"actions": items} }
	old := map[string]any{"id": "1", "comment": "备注"}
	current := map[string]any{"id": "2", "comment": "<p>原因：A &amp; B<br>解决：修复</p>"}
	if bugHasNewComment(history(old), history(old), "备注") {
		t.Fatal("old action cannot confirm a submission")
	}
	if !bugHasNewComment(history(old), history(old, current), "原因：A & B\n解决：修复") {
		t.Fatal("new action not reconciled")
	}
	if bugMatch(map[string]any{"steps": "<p>A B</p>"}, map[string]any{"steps": "AB"}, bugFields) {
		t.Fatal("different words matched")
	}
	if bugMatch(map[string]any{"title": "1"}, map[string]any{"title": "001"}, bugFields) {
		t.Fatal("different titles matched numerically")
	}
	if createdBugTaskID(map[string]any{"locate": "/pro/project-story-1421.html"}, "bug", "bugId") != 0 {
		t.Fatal("unrelated route accepted")
	}
}

func TestBugCustomFieldsAndCredentialsAreSeparated(t *testing.T) {
	row := map[string]any{"id": "1", "password": "secret", "custom_impact": "shipping", "custom_accessToken": "secret", "account": map[string]any{"password": "secret"}}
	for _, detail := range []bool{false, true} {
		got, err := bugRow(row, detail)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if got["custom_impact"] != "shipping" || strings.Contains(string(b), "secret") {
			t.Errorf("invalid public Bug fields: %v", got)
		}
	}
}

func TestBulkResolveChecksScopeBeforePosting(t *testing.T) {
	row := map[string]any{"id": "123", "product": "16", "assignedTo": "me", "status": "active"}
	var actions []map[string]string
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/pro/bug-view-123.json":
			data, _ := json.Marshal(map[string]any{"bug": row, "actions": actions})
			json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": string(data)})
		case r.URL.Path == "/pro/bug-resolve-123.html" && r.Method == "GET":
			fmt.Fprint(w, `<form><input name="resolution"><input name="resolvedBuild"><textarea name="comment"></textarea></form>`)
		case r.URL.Path == "/pro/bug-resolve-123.html" && r.Method == "POST":
			posts++
			row["resolution"], row["resolvedBuild"], row["status"] = r.FormValue("resolution"), r.FormValue("resolvedBuild"), "resolved"
			actions = append(actions, map[string]string{"id": "1", "comment": r.FormValue("comment")})
			fmt.Fprint(w, `{"result":"success"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	}))
	defer server.Close()
	c, err := NewClientFromURL(server.URL+"/pro", Config{})
	if err != nil {
		t.Fatal(err)
	}
	s := Session{Client: c}
	for _, tc := range []struct {
		product int
		account string
		wantOK  bool
	}{
		{99, "me", false}, {16, "other", false}, {16, "me", true}, {16, "me", false},
	} {
		before := posts
		_, err := s.VerifiedBugTask(context.Background(), "zentao/bug/resolve", map[string]any{
			"bugId": 123, "expectedProductId": tc.product, "expectedAssignedTo": tc.account, "comment": "类型：代码错误\n原因：测试\n解决：修复",
		})
		if (err == nil) != tc.wantOK || (posts != before) != tc.wantOK {
			t.Fatalf("%+v: posts %d -> %d, err %v", tc, before, posts, err)
		}
	}
}
