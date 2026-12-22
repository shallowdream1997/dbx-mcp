package zentao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/net/html"
	"maps"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Form names differ from the workbench's public RPC parameter names.
var bugFields = map[string]string{
	"title": "title", "productId": "product", "projectId": "project", "moduleId": "module", "assignedTo": "assignedTo",
	"type": "type", "status": "status", "resolution": "resolution", "severity": "severity", "pri": "pri", "openedBuild": "openedBuild",
	"os": "os", "browser": "browser", "steps": "steps", "deadline": "deadline", "storyId": "story", "taskId": "task",
	"keywords": "keywords", "mailto": "mailto", "comment": "comment",
}
var taskFields = map[string]string{
	"projectId": "project", "productId": "product", "buildId": "build", "owner": "owner", "begin": "begin", "end": "end",
	"pri": "pri", "status": "status", "name": "name", "desc": "desc", "mailto": "mailto",
}

func bugNumber(v any) (int, bool) {
	if n, ok := v.(int); ok {
		return n, n >= 0
	}
	if _, b := v.(bool); b {
		return 0, false
	}
	n, err := strconv.Atoi(asString(v))
	return n, err == nil && n >= 0
}
func bugID(m map[string]any, key string) (int, error) {
	if n, ok := bugNumber(m[key]); ok && n > 0 {
		return n, nil
	}
	return 0, fmt.Errorf("%w: 缺少有效的 %s", ErrInvalidParam, key)
}
func bugFlag(v any) any {
	if b, ok := v.(bool); ok {
		return b
	}
	if i, ok := bugNumber(v); ok && (i == 0 || i == 1) {
		return i == 1
	}
	return nil
}

func (s *Session) bugData(ctx context.Context, path string) (map[string]any, error) {
	raw, err := s.get(ctx, path)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	if err = d.Decode(&data); err != nil || data == nil {
		return nil, fmt.Errorf("%w: 禅道返回的数据格式无效", ErrUpstream)
	}
	return data, nil
}

func bugRows(v any) ([]map[string]any, error) {
	rows := []map[string]any{}
	add := func(v any) error {
		row, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%w: 禅道记录格式有误", ErrUpstream)
		}
		rows = append(rows, row)
		return nil
	}
	switch list := v.(type) {
	case []any:
		for _, r := range list {
			if err := add(r); err != nil {
				return nil, err
			}
		}
	case map[string]any:
		for _, r := range list {
			if err := add(r); err != nil {
				return nil, err
			}
		}
		sort.SliceStable(rows, func(i, j int) bool { a, _ := bugNumber(rows[i]["id"]); b, _ := bugNumber(rows[j]["id"]); return a < b })
	default:
		return nil, fmt.Errorf("%w: 禅道未返回预期的记录列表", ErrUpstream)
	}
	return rows, nil
}
func bugPeople(v any) map[string]string {
	users := map[string]string{}
	for k, x := range asObject(v) {
		switch who := x.(type) {
		case string:
			users[k] = who
		case map[string]any:
			if label, ok := who["realname"].(string); ok {
				account := asString(who["account"])
				if account == "" {
					account = k
				}
				users[account] = label
			}
		}
	}
	return users
}
func asObject(v any) map[string]any { o, _ := v.(map[string]any); return o }
func bugPrivateField(key string) bool {
	lower := strings.ToLower(key)
	for _, s := range []string{"pass", "token", "secret", "cookie", "session", "credential", "authorization", "api_key", "apikey", "privatekey", "private_key", "salt"} {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

func bugRow(r map[string]any, detail bool) (map[string]any, error) {
	n, err := bugID(r, "id")
	if err != nil {
		return nil, fmt.Errorf("%w: Bug 编号无效", ErrUpstream)
	}
	// Expose only business fields even when a customized page embeds unrelated account metadata.
	b := map[string]any{}
	for _, key := range strings.Fields("id title product module project branch story task plan severity pri type status assignedTo openedBy openedDate resolvedBy resolution resolvedDate closedBy closedDate openedBuild keywords steps os browser hardware found duplicateBug confirmed deadline color resolvedBuild mailto") {
		if v, ok := r[key]; ok {
			b[key] = v
		}
	}
	// Details may carry deployment-specific fields. Lists keep the compact schema and named custom fields.
	for key, value := range r {
		if bugPrivateField(key) {
			continue
		}
		if detail || strings.HasPrefix(key, "custom_") || strings.HasPrefix(key, "cf_") {
			switch value.(type) {
			case string, json.Number, float64, bool, nil:
				b[key] = value
			}
		}
	}
	b["id"] = n
	b["confirmed"] = bugFlag(r["confirmed"])
	for dst, src := range map[string]string{"productId": "product", "moduleId": "module", "projectId": "project", "storyId": "story", "taskId": "task", "pri": "pri", "severity": "severity"} {
		if v, ok := bugNumber(r[src]); ok {
			b[dst] = v
		}
	}
	return b, nil
}

var bugBrowseToken = regexp.MustCompile(`^[A-Za-z0-9]+$`)
var bugOrderToken = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func (s *Session) verifiedBugList(ctx context.Context, p map[string]any) (any, error) {
	product, err := bugID(p, "productId")
	if err != nil {
		return nil, err
	}
	module, validModule := bugNumber(p["moduleId"])
	if p["moduleId"] != nil && !validModule {
		return nil, fmt.Errorf("%w: moduleId", ErrInvalidParam)
	}
	browse := firstNonEmpty(asString(p["browseType"]), "unclosed")
	if module > 0 {
		browse = "byModule"
	}
	order := firstNonEmpty(asString(p["orderBy"]), "id_desc")
	if !bugBrowseToken.MatchString(browse) || !bugOrderToken.MatchString(order) {
		return nil, fmt.Errorf("%w: Bug 筛选或排序无效", ErrInvalidParam)
	}
	page, _ := bugNumber(p["page"])
	size, ok := bugNumber(p["pageSize"])
	if !ok {
		size = 20
	}
	size = max(1, min(size, 200))
	page = max(page, 1)
	// ZenTao echoes an old nonzero count back, which masks concurrent inserts during bulk confirmation.
	data, err := s.bugData(ctx, fmt.Sprintf("bug-browse-%d-0-%s-%d-%s-0-%d-%d.json", product, browse, module, order, size, page))
	if err != nil {
		return nil, err
	}
	rows, err := bugRows(data["bugs"])
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
		rows[i], err = bugRow(row, false)
		if err != nil {
			return nil, err
		}
	}
	if order == "id_asc" || order == "id_desc" {
		sort.SliceStable(rows, func(i, j int) bool {
			a := rows[i]["id"].(int)
			b := rows[j]["id"].(int)
			if order == "id_desc" {
				return a > b
			}
			return a < b
		})
	}
	total, ok := bugNumber(asObject(data["pager"])["recTotal"])
	if !ok {
		total, ok = bugNumber(data["recTotal"])
	}
	if !ok {
		if page != 1 || len(rows) >= size {
			return nil, fmt.Errorf("%w: 无法核实 Bug 总数，请刷新", ErrUpstream)
		}
		total = len(rows)
	}
	return map[string]any{"items": rows, "users": bugPeople(data["users"]), "page": page, "pageSize": size, "total": total, "pageTotal": (total + size - 1) / size}, nil
}

type bugSnapshot struct{ row, data map[string]any }

func (s *Session) bugSnapshot(ctx context.Context, kind string, id int) (bugSnapshot, error) {
	data, err := s.bugData(ctx, fmt.Sprintf("%s-view-%d.json", kind, id))
	if err != nil {
		return bugSnapshot{}, err
	}
	row := asObject(data[kind])
	if kind == "testtask" {
		for _, k := range []string{"task", "testtask", "testTask"} {
			if m := asObject(data[k]); m != nil {
				row = m
				break
			}
		}
	}
	if n, ok := bugNumber(row["id"]); !ok || n != id {
		return bugSnapshot{}, fmt.Errorf("%w: 详情 ID 与请求不一致", ErrUpstream)
	}
	return bugSnapshot{row, data}, nil
}
func (s *Session) verifiedBugDetail(ctx context.Context, p map[string]any) (any, error) {
	id, err := bugID(p, "bugId")
	if err != nil {
		return nil, err
	}
	snap, err := s.bugSnapshot(ctx, "bug", id)
	if err != nil {
		return nil, err
	}
	row, err := bugRow(snap.row, true)
	if err != nil {
		return nil, err
	}
	actions, _ := bugRows(snap.data["actions"])
	if actions == nil {
		actions = []map[string]any{}
	}
	modules, _ := bugRows(snap.data["modulePath"])
	if modules == nil {
		modules = []map[string]any{}
	}
	for _, action := range actions {
		for key := range action {
			switch key {
			case "id", "actor", "action", "date", "comment":
			default:
				delete(action, key)
			}
		}
	}
	for _, node := range modules {
		for key := range node {
			switch key {
			case "id", "parent", "name", "path":
			default:
				delete(node, key)
			}
		}
	}
	return map[string]any{"bug": row, "users": bugPeople(snap.data["users"]), "actions": actions, "modulePath": modules}, nil
}

func bugListValues(v any) []string {
	out := []string{}
	switch v := v.(type) {
	case []any:
		for _, i := range v {
			out = append(out, bugListValues(i)...)
		}
	case []string:
		for _, i := range v {
			out = append(out, bugListValues(i)...)
		}
	default:
		for _, part := range strings.Split(asString(v), ",") {
			if val := strings.TrimSpace(part); val != "" {
				out = append(out, val)
			}
		}
	}
	return out
}
func bugPlain(s, sep string) string {
	lexer := html.NewTokenizer(strings.NewReader(s))
	var words []string
	for {
		switch lexer.Next() {
		case html.ErrorToken:
			return strings.Join(words, sep)
		case html.TextToken:
			words = append(words, strings.Fields(string(lexer.Text()))...)
		}
	}
}
func bugMatch(row, input map[string]any, fields map[string]string) bool {
	for param, name := range fields {
		want, ok := input[param]
		if !ok || name == "comment" {
			continue
		}
		have, ok := row[name]
		if !ok {
			return false
		}
		switch name {
		case "steps", "desc":
			s, ok := have.(string)
			if !ok || bugPlain(s, " ") != bugPlain(asString(want), " ") {
				return false
			}
		case "openedBuild", "mailto", "browser", "os":
			a, b := bugListValues(want), bugListValues(have)
			sort.Strings(a)
			sort.Strings(b)
			if !slices.Equal(a, b) {
				return false
			}
		default:
			if (name == "deadline" || name == "begin" || name == "end") && want == "" && (have == "" || strings.HasPrefix(asString(have), "0000-00-00")) {
				continue
			}
			switch name {
			case "product", "project", "module", "story", "task", "plan", "build", "severity", "pri", "duplicateBug":
				if a, ok := bugNumber(want); ok {
					if b, yes := bugNumber(have); yes && a == b {
						continue
					}
				}
			}
			if !reflect.DeepEqual(have, want) {
				return false
			}
		}
	}
	return true
}
func bugHasNewComment(before, after map[string]any, note string) bool {
	if strings.TrimSpace(note) == "" {
		return true
	}
	old, _ := bugRows(before["actions"])
	known := map[string]bool{}
	for _, a := range old {
		known[asString(a["id"])] = true
	}
	next, _ := bugRows(after["actions"])
	for _, a := range next {
		id := asString(a["id"])
		if id != "" && !known[id] && bugPlain(asString(a["comment"]), "") == bugPlain(note, "") {
			return true
		}
	}
	return false
}
func (s *Session) bugCandidates(ctx context.Context, kind string, product int, title string) (map[int]bool, error) {
	path := fmt.Sprintf("bug-browse-%d-0-all-0-id_desc-0-100-1.json", product)
	keys := []string{"bugs"}
	name := "title"
	if kind == "testtask" {
		path = fmt.Sprintf("testtask-browse-%d-0-local,totalStatus-id_desc-0-100-1.json", product)
		keys = []string{"tasks", "testtasks", "testTasks"}
		name = "name"
	}
	data, err := s.bugData(ctx, path)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if raw, ok := data[key]; ok {
			list, err := bugRows(raw)
			if err != nil {
				return nil, err
			}
			ids := map[int]bool{}
			for _, r := range list {
				if r[name] == title {
					n, err := bugID(r, "id")
					if err != nil {
						return nil, err
					}
					ids[n] = true
				}
			}
			return ids, nil
		}
	}
	return nil, fmt.Errorf("%w: 未能读取候选记录", ErrUpstream)
}
func createdBugTaskID(reply map[string]any, kind, key string) int {
	for _, k := range []string{"id", key} {
		if n, ok := bugNumber(reply[k]); ok && n > 0 {
			return n
		}
	}
	u, err := url.Parse(asString(reply["locate"]))
	if err != nil {
		return 0
	}
	part := path.Base(u.Path)
	prefix := kind + "-view-"
	if !strings.HasPrefix(part, prefix) || !strings.HasSuffix(part, ".html") {
		return 0
	}
	n, _ := bugNumber(strings.TrimSuffix(strings.TrimPrefix(part, prefix), ".html"))
	return n
}
func bugSetInput(f *Form, name string, value any) error {
	switch v := value.(type) {
	case string:
		for _, c := range f.Fields {
			if c.name == name+"[]" && (name == "mailto" || name == "openedBuild" || name == "os" || name == "browser") {
				return f.SetField(name, bugListValues(v))
			}
		}
		return f.SetField(name, []string{v})
	case int:
		return f.SetField(name, []string{strconv.Itoa(v)})
	case float64, json.Number:
		return f.SetField(name, []string{asString(v)})
	case []any, []string:
		return f.SetField(name, bugListValues(v))
	default:
		return fmt.Errorf("%w: 禅道字段 %s 类型无效", ErrInvalidParam, name)
	}
}

// VerifiedBugTask is shared by the workbench and MCP. Only GETs may retry;
// ambiguous POST results are reconciled against a new row or field/history change.
func (s *Session) VerifiedBugTask(ctx context.Context, method string, p map[string]any) (any, error) {
	if method == "zentao/bugs" {
		return s.verifiedBugList(ctx, p)
	}
	if method == "zentao/bug" {
		return s.verifiedBugDetail(ctx, p)
	}
	if err := s.guardWrite(); err != nil {
		return nil, err
	}
	input := maps.Clone(p)
	kind, key, titleKey, fields := "bug", "bugId", "title", bugFields
	if strings.HasPrefix(method, "zentao/testtask/") {
		kind, key, titleKey, fields = "testtask", "taskId", "name", taskFields
	}
	op := path.Base(method)
	create := op == "create"
	var n, product int
	var err error
	if create {
		product, err = bugID(input, "productId")
	} else {
		n, err = bugID(input, key)
		delete(input, "productId")
	}
	if err != nil {
		return nil, err
	}
	title := asString(input[titleKey])
	if create && strings.TrimSpace(title) == "" {
		return nil, fmt.Errorf("%w: 名称不能为空", ErrInvalidParam)
	}
	var target, marker string
	switch method {
	case "zentao/bug/create":
		module, _ := bugNumber(input["moduleId"])
		target = fmt.Sprintf("bug-create-%d-0-%d.html?onlyBody=yes", product, module)
		marker = "title"
	case "zentao/bug/edit":
		target = fmt.Sprintf("bug-edit-%d.html?onlyBody=yes", n)
		marker = "title"
	case "zentao/bug/assign":
		target = fmt.Sprintf("bug-assignTo-%d.html?onlyBody=yes", n)
		marker = "assignedTo"
		fields = map[string]string{"assignedTo": "assignedTo", "comment": "comment"}
		if strings.TrimSpace(asString(input["assignedTo"])) == "" {
			return nil, fmt.Errorf("%w: 请选择指派人", ErrInvalidParam)
		}
	case "zentao/bug/confirm":
		target = fmt.Sprintf("bug-confirmBug-%d.html?onlybody=yes", n)
		marker = "assignedTo"
		fields = map[string]string{"assignedTo": "assignedTo", "comment": "comment"}
	case "zentao/bug/resolve":
		target = fmt.Sprintf("bug-resolve-%d.html?onlyBody=yes", n)
		marker = "resolution"
		fields = map[string]string{"resolution": "resolution", "resolvedBuild": "resolvedBuild", "resolvedDate": "resolvedDate", "assignedTo": "assignedTo", "duplicateBug": "duplicateBug", "comment": "comment"}
		if _, ok := input["resolution"]; !ok {
			input["resolution"] = "fixed"
		}
		if !resolutionValues[asString(input["resolution"])] {
			return nil, fmt.Errorf("%w: resolution", ErrInvalidParam)
		}
		if _, ok := input["resolvedBuild"]; !ok && input["resolution"] == "fixed" {
			input["resolvedBuild"] = "trunk"
		}
		if input["resolution"] != "duplicate" {
			delete(input, "duplicateBug")
		}
	case "zentao/testtask/create":
		project, err := bugID(input, "projectId")
		if err != nil {
			return nil, err
		}
		target = fmt.Sprintf("testtask-create-0-%d.html", project)
		marker = "name"
	case "zentao/testtask/edit":
		target = fmt.Sprintf("testtask-edit-%d.html", n)
		marker = "name"
	default:
		return nil, fmt.Errorf("%w: 不支持的禅道操作", ErrInvalidParam)
	}
	form, err := s.getForm(ctx, target, marker)
	if err != nil {
		return nil, err
	}
	var before bugSnapshot
	if !create {
		before, err = s.bugSnapshot(ctx, kind, n)
		if err != nil {
			return nil, err
		}
	}
	if op == "confirm" || op == "resolve" {
		if expected, ok := input["expectedAssignedTo"]; ok {
			account, valid := expected.(string)
			if !valid || account == "" || before.row["assignedTo"] != account {
				return nil, fmt.Errorf("%w: Bug 指派人已变更，请刷新列表", ErrInvalidParam)
			}
		}
		if _, ok := input["expectedProductId"]; ok {
			expected, err := bugID(input, "expectedProductId")
			actual, valid := bugNumber(before.row["product"])
			if err != nil || !valid || actual != expected || before.row["status"] != "active" {
				return nil, fmt.Errorf("%w: Bug 产品或状态已变更，请刷新列表", ErrInvalidParam)
			}
		}
	}
	if op == "confirm" {
		if before.row["status"] != "active" || bugFlag(before.row["confirmed"]) != false {
			return nil, fmt.Errorf("%w: Bug 已确认或不再是激活状态，请刷新", ErrInvalidParam)
		}
		if asString(input["assignedTo"]) == "" {
			input["assignedTo"] = before.row["assignedTo"]
		}
		for _, name := range []string{"type", "pri", "mailto"} {
			if v := before.row[name]; v != nil && form.Has(name) {
				if err := bugSetInput(form, name, v); err != nil {
					return nil, err
				}
			}
		}
	}
	for param, name := range fields {
		if v, ok := input[param]; ok {
			if err := bugSetInput(form, name, v); err != nil {
				return nil, err
			}
		}
	}
	var old map[int]bool
	if create {
		required := []string{"title", "openedBuild", "steps"}
		if kind == "testtask" {
			required = []string{"name", "project", "build", "begin", "end"}
		}
		if kind == "testtask" && form.Has("owner") {
			required = append(required, "owner")
		}
		if kind == "bug" && form.Has("os") {
			if strings.TrimSpace(strings.Join(form.ControlValue("os"), "")) == "" {
				if inferred := ResolveBugOS(asString(input["type"])); inferred != "" {
					form.Set("os", []string{inferred})
					input["os"] = inferred
				}
			}
			required = append(required, "os")
		}
		if err := form.require(required...); err != nil {
			return nil, err
		}
		old, _ = s.bugCandidates(ctx, kind, product, title)
	}
	raw, postErr := s.postRenderedForm(ctx, form)
	reply := map[string]any{}
	_ = json.Unmarshal(raw, &reply)
	if errors.Is(postErr, ErrForbidden) || errors.Is(postErr, ErrLoginRequired) || errors.Is(postErr, ErrNotFound) {
		return nil, postErr
	}
	if reply["result"] == "fail" || reply["status"] == "fail" {
		reason, _ := json.Marshal(reply["message"])
		return nil, fmt.Errorf("%w: 禅道拒绝了该操作 %s", ErrUpstream, messageText(reason))
	}
	if postErr == nil && reply["result"] != "success" {
		postErr = fmt.Errorf("%w: 禅道提交结果不确定，请核对后再试", ErrUpstream)
	}
	if create {
		if postErr == nil {
			n = createdBugTaskID(reply, kind, key)
		}
		if n == 0 && old != nil {
			newIDs, err := s.bugCandidates(ctx, kind, product, title)
			if err == nil {
				for id := range old {
					delete(newIDs, id)
				}
				if len(newIDs) == 1 {
					for id := range newIDs {
						n = id
					}
				}
			}
		}
		if n == 0 {
			if postErr != nil {
				return nil, postErr
			}
			return nil, fmt.Errorf("%w: 禅道已接受创建，但无法唯一核实记录编号，请核对列表", ErrUpstream)
		}
	}
	after, err := s.bugSnapshot(ctx, kind, n)
	if err != nil {
		return nil, fmt.Errorf("%w: 已提交，请核对 %s #%d 的详情", ErrUpstream, kind, n)
	}
	matches := func(row map[string]any) bool {
		return bugMatch(row, input, fields) && (op != "confirm" || bugFlag(row["confirmed"]) == true) && (op != "resolve" || row["status"] == "resolved")
	}
	comment := asString(input["comment"])
	if !matches(after.row) || !bugHasNewComment(before.data, after.data, comment) {
		if postErr != nil {
			return nil, postErr
		}
		return nil, fmt.Errorf("%w: 已提交，但 %s #%d 的字段或备注尚未核实，请刷新核对", ErrUpstream, kind, n)
	}
	if !create && postErr != nil && matches(before.row) && strings.TrimSpace(comment) == "" {
		return nil, postErr
	}
	return map[string]any{"ok": true, key: n}, nil
}
