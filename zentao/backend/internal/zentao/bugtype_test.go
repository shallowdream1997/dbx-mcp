package zentao

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveBugOS(t *testing.T) {
	cases := map[string]string{
		"config":                       "deploy",
		"missing_deploy":               "deploy",
		"codeerror":                    "codeerr",
		"pagination":                   "codeerr",
		"designdefect":                 "requirements",
		"interfacedatavalidation":      "optimize",
		"ios":                          "compatible",
		"db_error":                     "env",
		"security_vulnerabilities":     "perf",
		"slow_query":                   "performan",
		"code_specification_exception": "specification",
		"ue":                           "ue",
		"other":                        "oth",
		"":                             "",
		"not_a_real_type":              "",
	}
	for bugType, want := range cases {
		if got := ResolveBugOS(bugType); got != want {
			t.Errorf("ResolveBugOS(%q) = %q, want %q", bugType, got, want)
		}
	}
}

func TestResolveBugOSTrimsInput(t *testing.T) {
	if got := ResolveBugOS("  config  "); got != "deploy" {
		t.Fatalf("got %q, want deploy", got)
	}
}

func TestBugOSByTypeKeepsOnlyKnownValues(t *testing.T) {
	mapped := bugOSByType([]Option{{Value: ""}, {Value: "deploy"}, {Value: "codeerr"}})
	if mapped["config"] != "deploy" || mapped["codeerror"] != "codeerr" {
		t.Fatalf("mapped = %v", mapped)
	}
	if _, ok := mapped["db_error"]; ok {
		t.Fatalf("db_error maps to env which is not in the product enum: %v", mapped)
	}
	if got := bugOSByType(nil); got != nil {
		t.Fatalf("empty enum should yield nil, got %v", got)
	}
	if got := bugOSByType([]Option{{Value: "windows"}, {Value: "linux"}}); got != nil {
		t.Fatalf("unrelated enum should yield nil, got %v", got)
	}
}

// zenTao writes answer with an HTML redirect script; the test server records the
// posted form so we can assert what was actually sent.
func bugWriteServer(t *testing.T, posted *map[string][]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			copied := map[string][]string{}
			for key, values := range r.PostForm {
				copied[key] = append([]string(nil), values...)
			}
			*posted = copied
			io.WriteString(w, `<script>self.location='/pro/bug-view-999.html'</script>`)
			return
		}
		io.WriteString(w, profileBody())
	}))
}

func TestCreateBugDerivesOSFromType(t *testing.T) {
	var posted map[string][]string
	server := bugWriteServer(t, &posted)
	defer server.Close()

	client, err := NewClientFromURL(server.URL, Config{AuthMode: "cookie", SessionCookie: "sid"})
	if err != nil {
		t.Fatal(err)
	}
	session := &Session{Client: client, Config: Config{AuthMode: "cookie", SessionCookie: "sid", ReadOnly: false}}

	result, err := session.CreateBug(context.Background(), CreateBugInput{
		ProductID:   16,
		ModuleID:    8383,
		ProjectID:   1421,
		Title:       "【SIT】[16141]【前端】弹窗 iframe 地址为 undefined",
		Severity:    3,
		Pri:         1,
		Type:        "config",
		Steps:       "<p>step</p>",
		OpenedBuild: "18941",
		// OS intentionally omitted: it must be derived from the type.
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Fatalf("result = %+v", result)
	}
	if got := posted["os"]; len(got) != 1 || got[0] != "deploy" {
		t.Fatalf("posted os = %v, want [deploy]", got)
	}
}

func TestCreateBugKeepsExplicitOS(t *testing.T) {
	var posted map[string][]string
	server := bugWriteServer(t, &posted)
	defer server.Close()

	client, _ := NewClientFromURL(server.URL, Config{AuthMode: "cookie", SessionCookie: "sid"})
	session := &Session{Client: client, Config: Config{AuthMode: "cookie", SessionCookie: "sid", ReadOnly: false}}

	if _, err := session.CreateBug(context.Background(), CreateBugInput{
		ProductID: 16, ModuleID: 8383, ProjectID: 1421, Title: "显式操作系统",
		Severity: 3, Pri: 1, Type: "config", Steps: "x",
		OpenedBuild: "18941", OS: "ue",
	}); err != nil {
		t.Fatal(err)
	}
	if got := posted["os"]; len(got) != 1 || got[0] != "ue" {
		t.Fatalf("posted os = %v, want [ue]", got)
	}
}

func TestCreateBugRejectsUnknownTypeWithoutOS(t *testing.T) {
	var posted map[string][]string
	server := bugWriteServer(t, &posted)
	defer server.Close()

	client, _ := NewClientFromURL(server.URL, Config{AuthMode: "cookie", SessionCookie: "sid"})
	session := &Session{Client: client, Config: Config{AuthMode: "cookie", SessionCookie: "sid", ReadOnly: false}}

	_, err := session.CreateBug(context.Background(), CreateBugInput{
		ProductID: 16, ModuleID: 8383, ProjectID: 1421, Title: "无操作系统",
		Severity: 3, Pri: 1, Type: "brand_new_type", Steps: "x", OpenedBuild: "18941",
	})
	if err == nil {
		t.Fatal("want invalid_params when neither os nor a known type is given")
	}
	if posted != nil {
		t.Fatalf("no HTTP write should be sent, got %v", posted)
	}
}

func TestEditBugDerivesOSFromType(t *testing.T) {
	var posted map[string][]string
	server := bugWriteServer(t, &posted)
	defer server.Close()

	client, _ := NewClientFromURL(server.URL, Config{AuthMode: "cookie", SessionCookie: "sid"})
	session := &Session{Client: client, Config: Config{AuthMode: "cookie", SessionCookie: "sid", ReadOnly: false}}

	if _, err := session.EditBug(context.Background(), EditBugInput{
		BugID: 24401, ProductID: 16, ModuleID: 8383, ProjectID: 1421,
		Title: "编辑时同样推导", Severity: 3, Pri: 1, Type: "db_error", Status: "active", Steps: "x",
	}); err != nil {
		t.Fatal(err)
	}
	if got := posted["os"]; len(got) != 1 || got[0] != "env" {
		t.Fatalf("posted os = %v, want [env]", got)
	}
}
