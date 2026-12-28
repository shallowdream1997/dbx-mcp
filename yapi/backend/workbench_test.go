package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"
)

// Exercise the YApi client without opening a socket or using a DBX profile.
type workbenchTransport func(*http.Request) any

func (mock workbenchTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	body, err := json.Marshal(object{"errcode": 0, "data": mock(r)})
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func TestWorkbenchCatalogScopesMetadata(t *testing.T) {
	c := newClient(config{base: "https://yapi.invalid", group: 1})
	c.http.Transport = workbenchTransport(func(r *http.Request) any {
		switch r.URL.RequestURI() {
		case "/api/project/get?id=2":
			return object{"_id": 2, "group_id": 1, "token": "private", "cat": []object{
				{"_id": 3, "project_id": 2, "name": "orders"},
				{"_id": 4, "project_id": 2, "name": "empty"},
			}}
		case "/api/group/get?id=1":
			return object{"_id": 1, "custom_field1": object{"enable": true, "name": "ticket", "token": "private"}}
		case "/api/interface/list_menu?project_id=2":
			item := object{"_id": 7, "project_id": 2, "catid": 3, "title": "from menu", "req_headers": "private"}
			return []object{{"_id": 3, "project_id": 2, "list": []object{
				item, item, {"_id": 8, "project_id": 12, "catid": 3},
				{"_id": 9, "project_id": 2, "catid": 4},
			}}}
		case "/api/interface/list?limit=200&page=1&project_id=2":
			return object{"list": []object{
				{"_id": 7, "project_id": 2, "catid": 3, "api_opened": false, "title": "ignore"},
				{"_id": 7, "project_id": 12, "catid": 3, "api_opened": true},
				{"_id": 7, "project_id": 2, "catid": 4, "api_opened": true},
			}}
		}
		t.Fatalf("unexpected request %s", r.URL)
		return nil
	})
	out, err := c.catalog(2)
	if err != nil {
		t.Fatal(err)
	}
	rows := out["list"].([]object)
	cats := out["categories"].([]object)
	if len(rows) != 1 || rows[0]["api_opened"] != false || rows[0]["title"] != "from menu" ||
		len(cats) != 2 || cats[0]["count"] != 1 || cats[1]["count"] != 0 || cats[0]["revision"] == nil {
		t.Fatal(out)
	}
	if record(record(out["project"])["custom_field"])["name"] != "ticket" {
		t.Fatal("missing group field label")
	}
	if b, _ := json.Marshal(out); bytes.Contains(b, []byte("private")) {
		t.Fatal("catalog exposed project credentials or full request details")
	}
}

func TestWorkbenchTagAndNotificationPatch(t *testing.T) {
	c := newClient(config{base: "https://yapi.invalid", group: 1})
	var sent object
	c.http.Transport = workbenchTransport(func(r *http.Request) any {
		switch r.URL.RequestURI() {
		case "/api/project/get?id=2":
			return object{"_id": 2, "group_id": 1, "role": "dev", "cat": []object{{"_id": 3, "project_id": 2}}}
		case "/api/interface/get?id=7":
			return object{"_id": 7, "project_id": 2, "catid": 3, "title": "original", "path": "/orders", "method": "GET",
				"req_query": []object{{"_id": "a", "name": "q", "value": "old", "extension": "preserved"}},
				"res_body":  "leave intact", "markdown": "leave intact", "token": "private"}
		case "/api/interface/up":
			if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
				t.Fatal(err)
			}
			return object{"nModified": 1}
		}
		t.Fatalf("unexpected request %s", r.URL)
		return nil
	})
	update := findTool("update_interface")
	// YApi autoAddTag looks up project_id after the update, even if the
	// caller did not opt in to email notifications.
	_, err := c.run(update, object{"project_id": 2, "id": 7, "tag": []any{"new"}})
	if err != nil || sent["project_id"] != float64(2) || len(array(sent["tag"])) != 1 {
		t.Fatalf("missing project for tag update: %v, %v", sent, err)
	}
	sent = nil
	_, err = c.run(update, object{
		"project_id": 2, "id": 7, "switch_notice": true, "title": "edited",
		"req_query": []any{object{"_id": "a", "name": "q", "value": ""}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Notifications use fields directly from the request rather than the database.
	if sent["catid"] != float64(3) || sent["id"] != float64(7) || sent["method"] != "GET" ||
		sent["path"] != "/orders" || sent["title"] != "edited" || sent["switch_notice"] != true {
		t.Fatalf("missing YApi metadata: %v", sent)
	}
	rows := array(sent["req_query"])
	if len(rows) != 1 || record(rows[0])["extension"] != "preserved" || record(rows[0])["value"] != "" ||
		sent["res_body"] != nil || sent["markdown"] != nil || sent["token"] != nil {
		t.Fatalf("lossy or over-broad patch: %v", sent)
	}
}

func TestMCPRevocationBeforeWrite(t *testing.T) {
	t.Setenv("DBX_PLUGIN_DATA_DIR", t.TempDir())
	c := newClient(config{base: "https://yapi.invalid"})
	c.mcpID, c.mcpName = "A", "update_interface"
	c.http.Transport = workbenchTransport(func(*http.Request) any {
		t.Fatal("revoked write reached YApi")
		return nil
	})
	for _, ops := range [][]tool{browseTools, adminTools} {
		for _, op := range ops {
			if knownPolicyTool(op.name) || findTool(op.name) != nil {
				t.Fatalf("workbench action %s is available externally", op.name)
			}
		}
	}
	change := func(rev string, enabled bool) (policyState, error) {
		return updatePolicy("A", object{"enabled": enabled, "allowedTools": []any{c.mcpName}, "revision": json.Number(rev)}, false)
	}
	if _, err := change("0", true); err != nil {
		t.Fatal(err)
	}
	if err := c.authorizeMCP(c.mcpID, c.mcpName); err != nil {
		t.Fatal(err)
	}
	if err := newClient(config{}).authorizeMCP("B", c.mcpName); err == nil {
		t.Fatal("grant crossed connection boundaries")
	}
	if _, err := change("1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := change("1", true); err == nil {
		t.Fatal("stale settings replaced a newer policy")
	}
	if _, err := c.write("/api/interface/up", object{"id": 7}); err == nil {
		t.Fatal("in-flight write ignored revocation")
	}
	if err := appendAudit("A", c.mcpName, false, object{"id": 7, "project_id": 2}, c.grants); err != nil {
		t.Fatal(err)
	}
	state, err := change("2", true)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(state.Policy.AllowedTools, c.mcpName) || !slices.Contains(state.Policy.AllowedTools, "get_interface") {
		t.Fatal("re-enabling must reset to read grants")
	}
	if len(state.Entries) != 1 || state.Entries[0].Revision != 2 || state.Entries[0].InterfaceID != 0 || state.Entries[0].ProjectID != 0 {
		t.Fatal("revoked call audit should show denial policy and omit identifiers")
	}
}

func TestPrivateGroupFollowRecord(t *testing.T) {
	c := newClient(config{base: "https://yapi.invalid", group: 1})
	c.http.Transport = workbenchTransport(func(r *http.Request) any {
		if r.URL.RequestURI() != "/api/project/list?group_id=1" {
			t.Fatalf("unexpected request %s", r.URL)
		}
		return object{"list": []object{
			{"_id": 5, "group_id": 1, "name": "personal"},
			{"_id": 7, "projectid": 26, "projectname": "followed", "follow": true},
			{"_id": 8, "group_id": 2, "name": "other"},
		}}
	})
	result, err := c.projects(1, "")
	if err != nil {
		t.Fatal(err)
	}
	projects := result["projects"].([]object)
	if len(projects) != 2 || number(projects[1]["_id"]) != 26 || projects[1]["name"] != "followed" {
		t.Fatal(projects)
	}
}
