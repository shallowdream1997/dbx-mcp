package zentao

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFormReplaysRenderedControls(t *testing.T) {
	const page = `<form>
	<script>const template='<input name="fake" value="x">';</script>
	<input type="hidden" name="token" value="x>&amp;y">
	<input name="title" value="old"><textarea name="spec">&lt;p&gt;old&lt;/p&gt;</textarea>
	<select name="module"><option value="">选择<option value="0">所有</select>
	<select name="reviewer"><option value="qa" selected>QA</select>
	<input type="checkbox" name="needNotReview[]" value="0">
	<input type="checkbox" name="stories[]" value="first" checked>
	<input type="checkbox" name="stories[]" value="second" checked></form>`
	f, err := ParseForm([]byte(page), "title")
	if err != nil {
		t.Fatal(err)
	}
	if f.Has("fake") || f.Values().Get("token") != "x>&y" || f.Values().Get("spec") != "<p>old</p>" || f.Values().Get("module") != "" {
		t.Fatal(f.Values())
	}
	options := f.Choices("module")
	if len(options) != 2 || options[0].Value != "" || !*options[0].Selected || *options[1].Selected {
		t.Fatal(options)
	}
	if err = f.SetField("stories", []string{"third", "fourth"}); err != nil {
		t.Fatal(err)
	}
	if got := f.Values()["stories[]"]; !reflect.DeepEqual(got, []string{"third", "fourth"}) {
		t.Fatal(got)
	}
	if err = f.SetField("unknown", []string{"new"}); err == nil {
		t.Fatal("unrendered field accepted")
	}
	if err = f.setReview(map[string]any{}); err != nil || f.Values().Get("reviewer") != "qa" || len(f.ControlValue("needNotReview")) != 0 {
		t.Fatal(err, f.Values())
	}
	if err = f.setReview(map[string]any{"noReview": true}); err != nil || f.Values().Get("needNotReview[]") != "0" || f.Has("reviewer") && len(f.ControlValue("reviewer")) != 0 {
		t.Fatal(err, f.Values())
	}
}

func TestCreateBuildReconcilesExactlyOneSubmission(t *testing.T) {
	for _, tc := range []struct {
		name         string
		extra        int
		postStatus   int
		postBody     string
		wrongProject bool
		wantID       int
	}{
		{"ambiguous HTML and a previous namesake", 1, 200, "<html>ok</html>", false, 81},
		{"no follow on HTTP 307", 1, 307, "", false, 81},
		{"concurrent duplicate titles", 2, 200, "<html>ok</html>", false, 0},
		{"explicit denial", 1, 200, `{"result":"fail","message":"名称无效"}`, false, 0},
		{"server returned a stale id", 0, 200, `{"result":"success","id":80}`, false, 0},
		{"different project", 1, 200, `{"result":"success","locate":"/pro/build-view-81.html?v=2#details"}`, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var submits, redirects atomic.Int32
			row := func(id, project int) map[string]any {
				return map[string]any{"id": id, "name": "同名", "project": project, "product": 7}
			}
			mux := http.NewServeMux()
			mux.HandleFunc("/project-build-42.json", func(w http.ResponseWriter, r *http.Request) {
				rows := []any{row(80, 42)}
				if submits.Load() > 0 {
					for i := 0; i < tc.extra; i++ {
						rows = append(rows, row(81+i, 42))
					}
				}
				json.NewEncoder(w).Encode(map[string]any{"builds": rows})
			})
			mux.HandleFunc("/build-create-42.html", func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					io.WriteString(w, `<form><input name="product"><input name="name"><input name="builder" value="qa"><input name="date" value="2026-11-09"><input name="uid" value="9"></form>`)
					return
				}
				submits.Add(1)
				if r.FormValue("uid") != "9" || r.FormValue("builder") != "qa" {
					t.Error("rendered defaults lost")
				}
				w.Header().Set("Location", "/unexpected")
				w.WriteHeader(tc.postStatus)
				io.WriteString(w, tc.postBody)
			})
			mux.HandleFunc("/unexpected", func(w http.ResponseWriter, r *http.Request) { redirects.Add(1) })
			mux.HandleFunc("/build-view-81.json", func(w http.ResponseWriter, r *http.Request) {
				project := 42
				if tc.wrongProject {
					project = 90
				}
				json.NewEncoder(w).Encode(map[string]any{"build": row(81, project)})
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			c, err := NewClientFromURL(srv.URL, Config{})
			if err != nil {
				t.Fatal(err)
			}
			s := Session{Client: c}
			result, err := s.ProjectOperation(context.Background(), "zentao/build/create", map[string]any{"productId": 7, "projectId": 42, "name": "同名"})
			if submits.Load() != 1 || redirects.Load() != 0 {
				t.Fatalf("submissions=%d redirects=%d", submits.Load(), redirects.Load())
			}
			if tc.wantID == 0 {
				if err == nil {
					t.Fatalf("unexpected success: %v", result)
				}
				if tc.name == "explicit denial" && !strings.Contains(err.Error(), "名称无效") {
					t.Fatal(err)
				}
				return
			}
			if err != nil || result.(map[string]any)["buildId"] != tc.wantID {
				t.Fatalf("result=%v err=%v", result, err)
			}
		})
	}
}
