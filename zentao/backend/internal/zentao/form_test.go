package zentao

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseFormPicksFormByMarker(t *testing.T) {
	page := []byte(`<html><body>
	<form id="other"><input name="custom" value="wrong"></form>
	<form method="post" enctype="multipart/form-data" id="dataform">
	  <input type="hidden" name="uid" value="7">
	  <input type="text" name="title" value="旧标题">
	  <select name="module"><option value="0">/</option><option value="9" selected>模块</option></select>
	  <select name="plan" multiple><option value="1" selected>A</option><option value="2" selected>B</option></select>
	  <textarea name="spec">&lt;p&gt;旧&lt;/p&gt;</textarea>
	  <input type="checkbox" name="needNotReview[]" value="1" checked>
	  <input type="file" name="files[]">
	  <input type="submit" name="submit" value="保存">
	</form></body></html>`)
	form, err := ParseForm(page, "title")
	if err != nil {
		t.Fatal(err)
	}
	if !form.Multipart {
		t.Fatalf("应当识别 multipart 表单: %+v", form)
	}
	if got := form.ControlValue("title"); len(got) != 1 || got[0] != "旧标题" {
		t.Fatalf("title = %v", got)
	}
	if got := form.ControlValue("module"); len(got) != 1 || got[0] != "9" {
		t.Fatalf("module = %v", got)
	}
	if got := form.ControlValue("plan"); len(got) != 2 {
		t.Fatalf("多选应保留两项: %v", got)
	}
	if !form.Has("needNotReview") || len(form.checkboxValues("needNotReview")) != 1 {
		t.Fatal("复选框未被识别")
	}
	if form.Has("files") || form.Has("submit") {
		t.Fatal("文件/提交按钮不应进入字段")
	}
	form.Set("title", []string{"新标题"})
	form.Set("needNotReview", nil)
	values := form.Values()
	if values.Get("title") != "新标题" {
		t.Fatalf("覆盖后 title = %s", values.Get("title"))
	}
	if _, exists := values["needNotReview[]"]; exists {
		t.Fatal("取消勾选后不应提交 needNotReview")
	}
	if values.Get("uid") != "7" {
		t.Fatal("未覆盖的隐藏字段应保持原值")
	}
	contentType, body, err := form.EncodeMultipart()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(contentType, "multipart/form-data") || !strings.Contains(string(body), "新标题") {
		t.Fatalf("multipart 编码异常: %s", contentType)
	}
}

func TestParseFormMissingMarker(t *testing.T) {
	if _, err := ParseForm([]byte(`<form><input name="x"></form>`), "title"); err == nil {
		t.Fatal("缺少目标字段时应报错")
	}
}

func TestParseBuildOptionsFiltersAndSorts(t *testing.T) {
	data := json.RawMessage(`{"builds":{
	  "4":{"id":"4","product":"16","project":"1421","name":"B4","builder":"qa","date":"2026-01-01","stories":"10,11,"},
	  "7":{"id":"7","product":"17","project":"1421","name":"B7"},
	  "9":{"id":"9","product":"16","project":"1421","name":"B9"},
	  "11":{"id":"11","product":"16","project":"999","name":"B11"}
	}}`)
	builds, err := parseBuildOptions(data, 16, 1421)
	if err != nil {
		t.Fatal(err)
	}
	if len(builds) != 2 || builds[0].ID != 9 || builds[1].ID != 4 {
		t.Fatalf("过滤/排序错误: %+v", builds)
	}
	if len(builds[1].StoryIDs) != 2 || builds[1].StoryIDs[0] != 10 {
		t.Fatalf("storyIds = %v", builds[1].StoryIDs)
	}
}

func TestParseBuildOptionsAcceptsArray(t *testing.T) {
	data := json.RawMessage(`{"builds":[{"id":1,"product":16,"project":1421,"name":"A"}]}`)
	builds, err := parseBuildOptions(data, 16, 1421)
	if err != nil || len(builds) != 1 || builds[0].Label != "A" {
		t.Fatalf("%v %+v", err, builds)
	}
}

func TestIDListShapes(t *testing.T) {
	if got := idList("2,4,"); len(got) != 2 || got[0] != 2 || got[1] != 4 {
		t.Fatalf("逗号串: %v", got)
	}
	if got := idList([]any{"3", float64(5)}); len(got) != 2 || got[1] != 5 {
		t.Fatalf("数组: %v", got)
	}
	if got := idList(map[string]any{"7": map[string]any{}}); len(got) != 1 || got[0] != 7 {
		t.Fatalf("映射: %v", got)
	}
}
