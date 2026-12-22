package zentao

import (
	"context"
	"testing"
)

func TestNormalizeRichText(t *testing.T) {
	cases := map[string]string{
		"":                          "",
		"   \n  ":                   "",
		"第一行\n第二行":                  "<p>第一行<br>第二行</p>",
		"第一行\n\n第三段":                "<p>第一行</p><p>第三段</p>",
		"a < b & c":                 "<p>a &lt; b &amp; c</p>",
		"<p>已有段落</p>":               "<p>已有段落</p>",
		"<div>a</div><div>b</div>":  "<div>a</div><div>b</div>",
		"<ul><li>x</li></ul>":       "<ul><li>x</li></ul>",
		"<TABLE><TR><TD>c</TD>":     "<TABLE><TR><TD>c</TD>",
		"  <p>带空白的 HTML</p>  ":      "<p>带空白的 HTML</p>",
		"见 https://a.example/x?a=1": "<p>见 https://a.example/x?a=1</p>",
	}
	for input, want := range cases {
		if got := NormalizeRichText(input); got != want {
			t.Errorf("NormalizeRichText(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCreateBugNormalizesPlainSteps(t *testing.T) {
	var posted map[string][]string
	server := bugWriteServer(t, &posted)
	defer server.Close()

	client, _ := NewClientFromURL(server.URL, Config{AuthMode: "cookie", SessionCookie: "sid"})
	session := &Session{Client: client, Config: Config{AuthMode: "cookie", SessionCookie: "sid", ReadOnly: false}}

	if _, err := session.CreateBug(context.Background(), CreateBugInput{
		ProductID: 16, ModuleID: 8383, ProjectID: 1421, Title: "纯文本步骤",
		Severity: 3, Pri: 1, Type: "config", OpenedBuild: "18941",
		Steps: "1. 打开页面\n2. 点按钮\n\n期望：正常",
	}); err != nil {
		t.Fatal(err)
	}
	got := posted["steps"]
	if len(got) != 1 || got[0] != "<p>1. 打开页面<br>2. 点按钮</p><p>期望：正常</p>" {
		t.Fatalf("posted steps = %v", got)
	}
}

func TestConfigBaseURL(t *testing.T) {
	cases := []struct {
		config Config
		want   string
	}{
		{Config{Scheme: "https", Host: "zentao.ux168.cn", Port: 443, BasePath: "/pro"}, "https://zentao.ux168.cn/pro"},
		{Config{Scheme: "https", Host: "zentao.ux168.cn", BasePath: "/pro"}, "https://zentao.ux168.cn/pro"},
		{Config{Scheme: "https", Host: "zentao.ux168.cn", Port: 8443, BasePath: "/pro"}, "https://zentao.ux168.cn:8443/pro"},
		{Config{Scheme: "http", Host: "10.0.0.9", Port: 80, BasePath: "/pro"}, "http://10.0.0.9/pro"},
		{Config{Scheme: "http", Host: "10.0.0.9", Port: 8080, BasePath: "/pro"}, "http://10.0.0.9:8080/pro"},
		{Config{Host: "zentao.ux168.cn", BasePath: ""}, "https://zentao.ux168.cn"},
	}
	for _, item := range cases {
		if got := item.config.BaseURL(); got != item.want {
			t.Errorf("BaseURL(%+v) = %q, want %q", item.config, got, item.want)
		}
	}
}
