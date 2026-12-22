package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
)

type businessFormTrace struct {
	path, query string
	posts       int
	values      url.Values
}

func businessFormServer(kind string, id int, route, controls string) (*httptest.Server, *businessFormTrace) {
	trace := &businessFormTrace{}
	record := map[string]any{"id": id, "status": "active", "confirmed": "0", "assignedTo": "tester", "type": "codeerror", "pri": "3"}
	actions := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		switch {
		case path == "my-profile.json":
			fmt.Fprint(w, profilePage())
		case path == route && r.Method == "GET":
			fmt.Fprint(w, "<form>")
			for _, name := range strings.Fields(controls) {
				fmt.Fprintf(w, `<input name="%s">`, name)
			}
			fmt.Fprint(w, "</form>")
		case path == route && r.Method == "POST":
			_ = r.ParseForm()
			trace.path = r.URL.Path
			trace.query = r.URL.RawQuery
			trace.values = r.PostForm
			trace.posts++
			for k, vs := range trace.values {
				record[strings.TrimSuffix(k, "[]")] = strings.Join(vs, ",")
			}
			if strings.Contains(route, "confirmBug") {
				record["confirmed"] = "1"
			}
			if strings.Contains(route, "resolve") {
				record["status"] = "resolved"
			}
			if comment := trace.values.Get("comment"); comment != "" {
				actions = append(actions, map[string]any{"id": len(actions) + 1, "comment": comment})
			}
			json.NewEncoder(w).Encode(map[string]any{"result": "success", "locate": fmt.Sprintf("/pro/%s-view-%d.html", kind, id)})
		case path == fmt.Sprintf("%s-view-%d.json", kind, id):
			key := kind
			if kind == "testtask" {
				key = "task"
			}
			json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{key: record, "actions": actions}})
		case strings.Contains(path, "-browse-"):
			key := "bugs"
			if kind == "testtask" {
				key = "tasks"
			}
			json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{key: []any{}}})
		default:
			http.NotFound(w, r)
		}
	}))
	return server, trace
}
