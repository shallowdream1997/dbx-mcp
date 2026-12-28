package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// No network requests. Exercise the same YApi envelope and JSON number handling
// as the workbench so IDs and zero-based environment indices behave identically.
type adminFixture struct {
	*client
	t              *testing.T
	group, project object
	members        []object
	post           func(string, object)
	rejectPost     bool
}

func newAdminFixture(t *testing.T) *adminFixture {
	f := &adminFixture{
		client: newClient(config{base: "https://yapi.invalid", group: 8}),
		t:      t,
		group: object{"_id": 8, "uid": 7, "type": "public", "group_name": "G", "role": "owner",
			"custom_field1": object{"name": "Case", "enable": true, "token": "hidden"}},
		project: object{"_id": 20, "group_id": 8, "uid": 7, "name": "P", "role": "owner",
			"project_type": "private", "switch_notice": true, "token": "hidden", "pre_script": "hidden", "icon": object{"token": "hidden"},
			"env": []object{
				{"name": "dev", "domain": "https://dev.invalid", "_id": "env-id",
					"header": []object{{"name": "X-Test", "value": "hidden"}},
					"global": []object{{"name": "key", "value": "hidden"}}},
				{"name": "legacy", "domain": "https://legacy.invalid?key=hidden"},
			},
			"tag": []object{{"name": "A", "desc": "tag", "token": "hidden"}},
			"cat": []any{object{"_id": 21, "project_id": 20, "name": "current", "desc": "original"},
				object{"_id": 22, "project_id": 99, "name": "other"}},
		},
		members: []object{{"uid": 7, "role": "dev"}, {"uid": 9, "role": "owner", "email_notice": true},
			{"uid": 10, "role": "guest", "password": "hidden"}, {"uid": 11, "role": "owner"}},
	}
	f.uid, f.http.Transport = 9, f
	return f
}

func (f *adminFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	var data any
	if r.Method == http.MethodPost {
		defer r.Body.Close()
		var body object
		d := json.NewDecoder(r.Body)
		d.UseNumber()
		if err := d.Decode(&body); err != nil {
			f.t.Fatal(err)
		}
		if f.post == nil {
			f.t.Fatalf("unexpected write %s", r.URL.Path)
		}
		callback := f.post
		f.post = nil
		callback(r.URL.Path, body)
		data = object{"token": "hidden"}
	} else {
		switch r.URL.RequestURI() {
		case "/api/group/get?id=8":
			data = f.group
		case "/api/group/list":
			data = []object{f.group}
		case "/api/project/get?id=20":
			data = f.project
		case "/api/project/get_member_list?id=20", "/api/group/get_member_list?id=8":
			data = f.members
		case "/api/user/search?q=test%2Bname":
			data = []object{{"uid": 9}, {"uid": 7}, {"uid": 12, "role": "admin"}, {"_id": 13, "username": "test+name", "token": "hidden"}}
		default:
			f.t.Fatalf("unexpected request %s", r.URL)
		}
	}
	result := object{"errcode": 0, "data": data}
	if f.rejectPost && r.Method == http.MethodPost {
		result = object{"errcode": 402, "errmsg": "environment header hidden"}
	}
	body, err := json.Marshal(result)
	if err != nil {
		f.t.Fatal(err)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func (f *adminFixture) call(name string, args object, reject bool) object {
	f.t.Helper()
	op := workbenchTool(name)
	if op == nil || findTool(name) != nil {
		f.t.Fatalf("%s must be workbench-only", name)
	}
	b, err := json.Marshal(args)
	if err != nil {
		f.t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var input object
	if err = d.Decode(&input); err != nil {
		f.t.Fatal(err)
	}
	result, err := f.workbench(op, input)
	if err != nil && strings.Contains(err.Error(), "hidden") {
		f.t.Fatalf("%s leaked sensitive data in an error", name)
	}
	if (err != nil) != reject || f.post != nil {
		f.t.Fatalf("%s: expected rejection %v, got %v, missing expected write %v", name, reject, err, f.post != nil)
	}
	b, err = json.Marshal(result)
	if err != nil || bytes.Contains(b, []byte("hidden")) {
		f.t.Fatalf("%s returned unsafe or invalid data", name)
	}
	return record(result)
}

func (f *adminFixture) expect(path string, body object, after func()) {
	f.t.Helper()
	f.post = func(p string, payload object) {
		want, _ := json.Marshal(body)
		got, _ := json.Marshal(payload)
		if p != path || !bytes.Equal(got, want) {
			f.t.Fatalf("got %s %s, want %s %s", p, got, path, want)
		}
		if after != nil {
			after()
		}
	}
}

func TestAdminSettings(t *testing.T) {
	f := newAdminFixture(t)
	p := f.call("get_project_settings", object{"project_id": 20}, false)
	if p["can_edit"] != true || p["can_manage"] != true || record(p["custom_field"])["name"] != "Case" ||
		p["project_type"] != "private" || p["switch_notice"] != true {
		t.Fatal(p)
	}
	env := p["env"].([]object)
	if env[1]["masked"] != true || env[1]["domain"] != "" || env[0]["header_count"] != 1 || env[0]["global_count"] != 1 {
		t.Fatal(env)
	}
	f.call("update_project_settings", object{"project_id": 20, "expected_revision": "stale", "name": "new"}, true)
	f.call("update_project_settings", object{"project_id": 20, "expected_revision": p["revision"], "pre_script": "x"}, true)
	f.call("update_project_settings", object{"project_id": 20, "expected_revision": p["revision"], "group_id": 11}, true)
	f.expect("/api/project/up", object{"id": 20, "group_id": 8, "strice": true, "is_json5": false, "name": "new"}, nil)
	f.call("update_project_settings", object{"project_id": 20, "expected_revision": p["revision"], "strice": true, "is_json5": false, "name": " new "}, false)
	g := f.call("get_group_settings", object{"group_id": 8}, false)
	custom := object{"enable": true, "name": "field"}
	f.expect("/api/group/up", object{"id": 8, "group_name": "new", "group_desc": "description", "custom_field1": custom}, nil)
	f.call("update_group_settings", object{"group_id": 8, "group_name": "new", "group_desc": "description", "custom_field": custom, "expected_revision": g["revision"]}, false)

	f.project["role"] = "dev"
	dev := f.call("get_project_settings", object{"project_id": 20}, false)
	if dev["can_edit"] != true || dev["can_manage"] != false {
		t.Fatal(dev)
	}
	f.call("update_project_settings", object{"project_id": 20, "expected_revision": dev["revision"], "name": "new"}, true)
	tag := []object{{"name": "tag", "desc": "tag description"}}
	f.expect("/api/project/up_tag", object{"id": 20, "tag": tag}, nil)
	f.call("update_project_tags", object{"project_id": 20, "expected_revision": dev["revision"], "tag": tag}, false)
	f.call("update_project_tags", object{"project_id": 20, "expected_revision": dev["revision"], "tag": []object{{"name": "A"}, {"name": " A "}}}, true)
}

func TestAdminEnvironment(t *testing.T) {
	f := newAdminFixture(t)
	p := f.call("get_project_settings", object{"project_id": 20}, false)
	save := func(rows []object, reject bool) {
		t.Helper()
		f.call("update_project_env", object{"project_id": 20, "expected_revision": p["revision"], "env": rows}, reject)
	}
	first := object{"name": "renamed", "domain": "https://dev.invalid", "source_index": 0}
	second := object{"name": "legacy", "domain": "", "source_index": 1}
	third := object{"name": "extra", "domain": "https://new.invalid"}
	save([]object{first}, true)
	save([]object{first, second, {"name": "other", "domain": "", "source_index": 1}}, true)
	save([]object{first, second, {"name": "other", "domain": "https://a:b@test.invalid"}}, true)
	save([]object{first, second, {"name": "other", "domain": "https://test.invalid", "header": []object{}}}, true)
	save([]object{second, {"name": "dev", "domain": "https://different.invalid", "source_index": 0}}, true)
	original := f.project["env"].([]object)
	renamed := selectFields(original[0], "_id", "domain", "header", "global")
	renamed["name"] = "renamed"
	f.expect("/api/project/up_env", object{"id": 20, "env": []object{original[1], renamed, third}}, nil)
	save([]object{second, first, third}, false)
	f.rejectPost = true
	f.expect("/api/project/up_env", object{"id": 20, "env": []object{renamed, original[1]}}, nil)
	save([]object{first, second}, true)
	original[0]["global"].([]object)[0]["value"] = "changed"
	save([]object{first, second}, true)
	delete(f.project, "env")
	p = f.call("get_project_settings", object{"project_id": 20}, false)
	save([]object{third}, true)
}

func TestAdminMembers(t *testing.T) {
	f := newAdminFixture(t)
	read := func() object { return f.call("list_members", object{"project_id": 20}, false) }
	state := read()
	if state["can_manage"] != true || state["can_add"] != true || memberByID(state, 9)["can_notice"] != true {
		t.Fatal(state)
	}
	for _, uid := range []int64{7, 9, 11, 999} {
		f.call("remove_member", object{"project_id": 20, "uid": uid, "expected_revision": state["revision"]}, true)
		f.call("change_member_role", object{"project_id": 20, "uid": uid, "role": "guest", "expected_revision": state["revision"]}, true)
	}
	users := f.call("search_users", object{"project_id": 20, "keyword": "test+name"}, false)["users"].([]object)
	if len(users) != 1 || number(users[0]["uid"]) != 13 {
		t.Fatal(users)
	}
	add := object{"project_id": 20, "uid": 13, "role": "guest", "expected_revision": state["revision"]}
	body := object{"id": 20, "member_uids": []int{13}, "role": "guest"}
	f.expect("/api/project/add_member", body, nil)
	f.call("add_member", add, true) // errcode 0 alone cannot confirm a membership change
	f.expect("/api/project/add_member", body, func() { f.members = append(f.members, object{"uid": 13, "role": "guest"}) })
	f.call("add_member", add, false)
	f.call("remove_member", object{"project_id": 20, "uid": 13, "expected_revision": state["revision"]}, true)
	state = read()
	f.expect("/api/project/change_member_role", object{"id": 20, "member_uid": 13, "role": "dev"}, func() { f.members[4]["role"] = "dev" })
	f.call("change_member_role", object{"project_id": 20, "uid": 13, "role": "dev", "expected_revision": state["revision"]}, false)
	state = read()
	f.expect("/api/project/change_member_email_notice", object{"id": 20, "member_uid": 9, "notice": false}, func() { f.members[1]["email_notice"] = false })
	f.call("change_member_notice", object{"project_id": 20, "uid": 9, "notice": false, "expected_revision": state["revision"]}, false)
	state = read()
	f.expect("/api/project/del_member", object{"id": 20, "member_uid": 13}, func() { f.members = f.members[:4] })
	f.call("remove_member", object{"project_id": 20, "uid": 13, "expected_revision": state["revision"]}, false)
	state = f.call("list_members", object{"group_id": 8}, false)
	f.expect("/api/group/change_member_role", object{"id": 8, "member_uid": 10, "role": "dev"}, func() { f.members[2]["role"] = "dev" })
	f.call("change_member_role", object{"group_id": 8, "uid": 10, "role": "dev", "expected_revision": state["revision"]}, false)
}

func TestAdminBoundaries(t *testing.T) {
	f := newAdminFixture(t)
	f.call("list_members", object{}, true)
	f.call("list_members", object{"group_id": 8, "project_id": 20}, true)
	f.call("list_members", object{"group_id": 99}, true)
	f.project["group_id"] = 100
	f.call("get_project_settings", object{"project_id": 20}, true)
	f.project["group_id"] = 8
	f.project["role"] = "dev"
	members := func() object { return f.call("list_members", object{"project_id": 20}, false) }
	dev := members()
	if dev["can_add"] != true || dev["can_manage"] != false {
		t.Fatal(dev)
	}
	f.call("add_member", object{"project_id": 20, "uid": 13, "role": "owner", "expected_revision": dev["revision"]}, true)
	f.call("remove_member", object{"project_id": 20, "uid": 10, "expected_revision": dev["revision"]}, true)
	f.project["role"] = "guest"
	f.call("search_users", object{"project_id": 20, "keyword": "test+name"}, true)
	f.call("create_category", object{"project_id": 20, "name": "new"}, true)
	f.project["role"] = "owner"
	f.group["type"] = "private"
	if members()["can_add"] != false {
		t.Fatal("private group permits adding members")
	}
	f.group["type"] = "public"
	f.uid = 0
	if members()["can_manage"] != false {
		t.Fatal("unknown account can manage users")
	}
	f.uid = 9
	f.cfg.readOnly = true
	if members()["can_manage"] != false {
		t.Fatal("read-only account can manage users")
	}
	f.call("create_category", object{"project_id": 20, "name": "new"}, true)
	f.cfg.readOnly = false
	f.mcpID = "dbx"
	f.call("list_members", object{"group_id": 8}, true)
	f.call("create_category", object{"project_id": 20, "name": "new"}, true)
}

func TestAdminCategory(t *testing.T) {
	f := newAdminFixture(t)
	rev := categories(f.project)[0]["revision"]
	f.call("create_category", object{"project_id": 20, "name": " current "}, true)
	f.call("update_category", object{"project_id": 20, "catid": 22, "name": "new", "expected_revision": rev}, true)
	f.call("update_category", object{"project_id": 20, "catid": 21, "name": "new", "expected_revision": "old"}, true)
	f.expect("/api/interface/add_cat", object{"project_id": 20, "name": "new", "desc": "desc"}, nil)
	f.call("create_category", object{"project_id": 20, "name": " new ", "desc": "desc"}, false)
	f.expect("/api/interface/up_cat", object{"catid": 21, "name": "new", "desc": "original"}, nil)
	f.call("update_category", object{"project_id": 20, "catid": 21, "name": "new", "expected_revision": rev}, false)
}
