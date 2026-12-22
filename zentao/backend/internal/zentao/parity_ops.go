package zentao

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
)

func formScalar(value any) (string, error) {
	switch v := value.(type) {
	case int:
		return strconv.Itoa(v), nil
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	default:
		return "", fmt.Errorf("%w: 表单字段格式无效", ErrInvalidParam)
	}
}

func formID(value any) (int, bool) {
	text, err := formScalar(value)
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(text)
	return n, err == nil && n >= 0
}

func projectIDParam(params map[string]any, key string) (int, error) {
	n, valid := formID(params[key])
	if !valid || n == 0 {
		return 0, fmt.Errorf("%w: 缺少有效的 %s", ErrInvalidParam, key)
	}
	return n, nil
}

// ProjectOperation preserves field presence for both MCP and the workbench. Omitted inputs
// retain the defaults of the form rendered for this connection and project.
func (s *Session) ProjectOperation(ctx context.Context, method string, params map[string]any) (any, error) {
	switch method {
	case "zentao/build/create":
		return s.createProjectRecord(ctx, "build", params)
	case "zentao/story/create":
		return s.createProjectRecord(ctx, "story", params)
	case "zentao/build/link-stories":
		build, err := projectIDParam(params, "buildId")
		if err != nil {
			return nil, err
		}
		var ids []int
		switch v := params["storyIds"].(type) {
		case []any:
			for _, x := range v {
				n, ok := formID(x)
				if !ok || n == 0 {
					return nil, fmt.Errorf("%w: 需求编号无效", ErrInvalidParam)
				}
				ids = append(ids, n)
			}
		case []int:
			ids = v
		default:
			return nil, fmt.Errorf("%w: 缺少需求数组", ErrInvalidParam)
		}
		return s.LinkStories(ctx, build, ids)
	case "zentao/project/builds", "zentao/story/form-options":
		project, err := projectIDParam(params, "projectId")
		if err != nil {
			return nil, err
		}
		product, err := projectIDParam(params, "productId")
		if err != nil {
			return nil, err
		}
		if method == "zentao/project/builds" {
			return s.ProjectBuilds(ctx, product, project)
		}
		return s.StoryFormOptions(ctx, product, project)
	default:
		return nil, fmt.Errorf("%w: 不支持的迭代操作", ErrInvalidParam)
	}
}

func (f *Form) overlay(params map[string]any, mapping [][2]string) error {
	for _, pair := range mapping {
		v, provided := params[pair[0]]
		if !provided {
			continue
		}
		var values []string
		switch items := v.(type) {
		case []any:
			for _, item := range items {
				text, err := formScalar(item)
				if err != nil {
					return err
				}
				values = append(values, text)
			}
		case []string:
			values = items
		default:
			text, err := formScalar(v)
			if err != nil {
				return err
			}
			values = []string{text}
			switch pair[1] {
			case "mailto", "openedBuild", "os", "browser":
				if strings.HasSuffix(f.fieldName(pair[1]), "[]") {
					values = nil
					for _, item := range strings.Split(text, ",") {
						if q := strings.TrimSpace(item); q != "" {
							values = append(values, q)
						}
					}
				}
			}
		}
		if err := f.SetField(pair[1], values); err != nil {
			return err
		}
	}
	return nil
}

var storyReviewFields = []string{"assignedTo", "reviewer", "reviewers", "reviewedBy"}

func (f *Form) setReview(params map[string]any) error {
	value, provided := params["noReview"]
	if !provided {
		return nil
	}
	skip, ok := value.(bool)
	if !ok {
		return fmt.Errorf("%w: 评审设置无效", ErrInvalidParam)
	}
	reviewer := ""
	for _, key := range storyReviewFields {
		if f.Has(key) {
			reviewer = key
			break
		}
	}
	if skip {
		choices := f.Choices("needNotReview")
		if len(choices) == 0 {
			return fmt.Errorf("%w: 该需求表单没有无需评审选项", ErrUpstream)
		}
		f.Set("needNotReview", []string{choices[0].Value})
		if reviewer != "" {
			f.Set(reviewer, nil)
		}
		return nil
	}
	f.SetIfPresent("needNotReview", nil)
	who, _ := params["reviewer"].(string)
	if strings.TrimSpace(who) == "" {
		return fmt.Errorf("%w: 请选择评审人", ErrInvalidParam)
	}
	if reviewer == "" {
		return fmt.Errorf("%w: 该需求表单没有评审人选项", ErrInvalidParam)
	}
	return f.SetField(reviewer, []string{who})
}

type projectRecord struct {
	kind, name       string
	product, project int
	params           map[string]any
}

func (s *Session) createProjectRecord(ctx context.Context, kind string, params map[string]any) (map[string]any, error) {
	if err := s.guardWrite(); err != nil {
		return nil, err
	}
	project, err := projectIDParam(params, "projectId")
	if err != nil {
		return nil, err
	}
	product, err := projectIDParam(params, "productId")
	if err != nil {
		return nil, err
	}
	var route, marker, titleKey string
	var mapping [][2]string
	var required []string
	if kind == "story" {
		for _, key := range []string{"moduleId", "planId"} {
			if value, ok := params[key]; ok {
				if _, valid := formID(value); !valid {
					return nil, fmt.Errorf("%w: %s 无效", ErrInvalidParam, key)
				}
			}
		}
		route = fmt.Sprintf("story-create-%d-0-0-0-%d.html", product, project)
		marker = "title"
		titleKey = "title"
		mapping = [][2]string{{"productId", "product"}, {"moduleId", "module"}, {"planId", "plan"}, {"title", "title"}, {"priority", "pri"}, {"description", "spec"}, {"acceptance", "verify"}}
		required = []string{"product", "module", "plan", "title"}
	} else {
		route = fmt.Sprintf("build-create-%d.html", project)
		marker = "builder"
		titleKey = "name"
		mapping = [][2]string{{"productId", "product"}, {"name", "name"}, {"builder", "builder"}, {"date", "date"}, {"description", "desc"}}
		required = []string{"product", "name", "builder", "date"}
	}
	form, err := s.getForm(ctx, route, marker)
	if err != nil {
		return nil, err
	}
	if err = form.overlay(params, mapping); err != nil {
		return nil, err
	}
	if kind == "story" {
		if err = form.setReview(params); err != nil {
			return nil, err
		}
	}
	if err = form.require(required...); err != nil {
		return nil, err
	}
	name := form.ControlValue(titleKey)[0]
	record := projectRecord{kind: kind, name: name, product: product, project: project, params: params}
	before, oldErr := s.projectMatches(ctx, record)
	reply, postErr, refused := s.postProjectForm(ctx, form)
	if refused {
		return nil, postErr
	}
	n := projectReplyID(reply, kind)
	direct := n > 0
	if !direct && oldErr == nil {
		after, err := s.projectMatches(ctx, record)
		if err == nil {
			for id := range after {
				if before[id] {
					continue
				}
				if n != 0 {
					n = 0
					break
				}
				n = id
			}
		}
	}
	if n <= 0 {
		if postErr != nil {
			return nil, postErr
		}
		return nil, fmt.Errorf("%w: 已提交，暂未核实新记录的编号，请在迭代列表核对后再试", ErrUpstream)
	}
	if before[n] {
		return nil, fmt.Errorf("%w: 返回的 %s #%d 在提交前已存在，请在迭代核对", ErrUpstream, kind, n)
	}
	if err = s.verifyCreatedProjectRecord(ctx, record, n, direct); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, kind + "Id": n, "verified": true}, nil
}

func (s *Session) projectMatches(ctx context.Context, r projectRecord) (map[int]bool, error) {
	result := map[int]bool{}
	if r.kind == "build" {
		builds, err := s.ProjectBuilds(ctx, r.product, r.project)
		if err != nil {
			return nil, err
		}
		for _, b := range builds {
			if b.Name == r.name {
				result[b.ID] = true
			}
		}
		return result, nil
	}
	data, err := s.get(ctx, fmt.Sprintf("project-story-%d-id_desc-all-0-0-50-1.json", r.project))
	if err != nil {
		return nil, err
	}
	var obj struct {
		Stories json.RawMessage `json:"stories"`
	}
	if err = json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("%w: 读取需求列表失败", ErrUpstream)
	}
	rows := asMapList(obj.Stories)
	if rows == nil {
		return nil, fmt.Errorf("%w: 需求列表格式无效", ErrUpstream)
	}
	for _, row := range rows {
		if row["title"] != r.name {
			continue
		}
		if v, ok := row["product"]; ok && asInt(v) != r.product {
			continue
		}
		if n := asInt(row["id"]); n > 0 {
			result[n] = true
		}
	}
	return result, nil
}

// Authorization and explicit validation failures are final. Ambiguous transport or HTML
// responses must be reconciled by a GET; replaying the POST could create duplicates.
func (s *Session) postProjectForm(ctx context.Context, f *Form) (map[string]any, error, bool) {
	raw, err := s.postRenderedForm(ctx, f)
	if err != nil {
		return nil, err, errors.Is(err, ErrForbidden) || errors.Is(err, ErrLoginRequired) || errors.Is(err, ErrNotFound)
	}
	raw = bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}))
	var reply map[string]any
	if json.Unmarshal(raw, &reply) == nil {
		if reply["result"] == "fail" || reply["status"] == "fail" {
			payload, _ := json.Marshal(reply["message"])
			return nil, fmt.Errorf("%w: 禅道拒绝了该操作 %s", ErrUpstream, messageText(payload)), true
		}
		if reply["result"] == "success" || reply["status"] == "success" || reply["success"] == true {
			return reply, nil, false
		}
	}
	if len(raw) > 0 && raw[0] == '<' {
		if _, err := parseWritePayload(raw, f.Path); err != nil {
			return nil, err, errors.Is(err, ErrForbidden) || errors.Is(err, ErrLoginRequired)
		}
	}
	return nil, fmt.Errorf("%w: 禅道返回结果无法确认，请核对数据再重试", ErrUpstream), false
}

func projectReplyID(reply map[string]any, kind string) int {
	for _, key := range []string{"id", kind + "Id"} {
		if n, ok := formID(reply[key]); ok && n > 0 {
			return n
		}
	}
	loc, _ := reply["locate"].(string)
	u, err := url.Parse(loc)
	if err != nil {
		return 0
	}
	base := path.Base(u.Path)
	num, ok := strings.CutPrefix(base, kind+"-view-")
	if !ok {
		return 0
	}
	num, ok = strings.CutSuffix(num, ".html")
	if !ok {
		return 0
	}
	n, _ := formID(num)
	return n
}

func (s *Session) verifyCreatedProjectRecord(ctx context.Context, r projectRecord, id int, direct bool) error {
	data, err := s.get(ctx, fmt.Sprintf("%s-view-%d.json", r.kind, id))
	if err != nil {
		return fmt.Errorf("%w: 已提交，请核对 %s #%d 的详情: %v", ErrUpstream, r.kind, id, err)
	}
	var detail map[string]json.RawMessage
	var row map[string]any
	if json.Unmarshal(data, &detail) != nil || json.Unmarshal(detail[r.kind], &row) != nil {
		return fmt.Errorf("%w: 无法核对 %s #%d 的详情", ErrUpstream, r.kind, id)
	}
	key := "name"
	if r.kind == "story" {
		key = "title"
	}
	if asInt(row["id"]) != id || asInt(row["product"]) != r.product || row[key] != r.name {
		return fmt.Errorf("%w: 新记录 %s #%d 的编号、产品或名称与提交数据不一致", ErrUpstream, r.kind, id)
	}
	if r.kind == "build" {
		if asInt(row["project"]) != r.project {
			return fmt.Errorf("%w: 版本 #%d 的所属迭代与提交数据不一致", ErrUpstream, id)
		}
		return nil
	}
	for _, key := range []string{"module", "plan"} {
		v, provided := r.params[key+"Id"]
		if !provided {
			continue
		}
		expected, valid := formID(v)
		if !valid {
			return fmt.Errorf("%w: %sId 无效", ErrInvalidParam, key)
		}
		saved, ok := formID(row[key])
		if ok && expected == saved {
			continue
		}
		found := false
		for _, n := range idList(row[key]) {
			if n == expected {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: 需求 #%d 的 %s 与提交数据不一致", ErrUpstream, id, key)
		}
	}
	if direct {
		matches, err := s.projectMatches(ctx, r)
		if err != nil || !matches[id] {
			return fmt.Errorf("%w: 需求 #%d 已创建，尚未在指定迭代中找到，请核对关联", ErrUpstream, id)
		}
	}
	return nil
}
