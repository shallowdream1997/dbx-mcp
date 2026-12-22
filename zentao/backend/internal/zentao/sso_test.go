package zentao

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// fakeSSO 起一对「登录中心 + 禅道」：登录中心校验账号密码、给出免密链接，
// 禅道校验链接里的 token 后下发 zentaosid。
type fakeSSO struct {
	portal     *httptest.Server
	zentao     *httptest.Server
	wantUser   string
	wantPass   string
	zentaoHits int
	linkHits   int
}

func newFakeSSO(t *testing.T, user, pass string) *fakeSSO {
	t.Helper()
	fake := &fakeSSO{wantUser: user, wantPass: pass}

	fake.zentao = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/pro/user-login"):
			if r.URL.Query().Get("account") != user || r.URL.Query().Get("password") != "portal-token" {
				io.WriteString(w, `<script>alert('登录失败')</script>`)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "zentaosid", Value: "fresh-sid", Path: "/pro/"})
			io.WriteString(w, "<html>ok</html>")
		case r.URL.Path == "/pro/my-profile.json":
			if !strings.Contains(r.Header.Get("Cookie"), "fresh-sid") {
				http.Error(w, "no session", http.StatusUnauthorized)
				return
			}
			io.WriteString(w, profileBody())
		default:
			http.NotFound(w, r)
		}
	}))

	fake.portal = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index_entry.php":
			http.SetCookie(w, &http.Cookie{Name: "PHPSESSID", Value: "p1", Path: "/"})
			io.WriteString(w, "<html>login</html>")
		case "/sign_in.php":
			_ = r.ParseForm()
			if r.Form.Get("userName") != fake.wantUser || r.Form.Get("password") != fake.wantPass {
				io.WriteString(w, `<script>alert('用户或密码错!');location='index.php'</script>`)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "uc_token_production", Value: "t1", Path: "/"})
			io.WriteString(w, "<html>ok</html>")
		case "/main.php":
			if cookie, err := r.Cookie("uc_token_production"); err != nil || cookie.Value != "t1" {
				http.Redirect(w, r, "/index_entry.php", http.StatusFound)
				return
			}
			io.WriteString(w, `<dl><a target='_blank' href='`+fake.portal.URL+`/other_system/zentao.php?userName=u&amp;passWord=p' title=ZENTAO><div><dd>禅道项目管理系统</dd></div></a></dl>`)
		case "/other_system/zentao.php":
			fake.linkHits++
			target := fake.zentao.URL + "/pro/user-login-L3Byby8=.html?account=" + url.QueryEscape(fake.wantUser) +
				"&password=portal-token"
			http.Redirect(w, r, target, http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() {
		fake.portal.Close()
		fake.zentao.Close()
	})
	return fake
}

func (f *fakeSSO) client(t *testing.T, password string) *Client {
	t.Helper()
	client, err := NewClientFromURL(f.zentao.URL+"/pro", Config{
		AuthMode: "sso", Username: f.wantUser, Password: password,
		SSOPortal: f.portal.URL, RequestTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// 完整链路：登录中心登录 → 取免密链接 → 禅道下发新会话 → 回读用户。
func TestSSOLoginFullChain(t *testing.T) {
	fake := newFakeSSO(t, "fixture-user", "s3cret-pw")
	client := fake.client(t, "s3cret-pw")

	user, err := client.Login(context.Background())
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if user.Account != "fixture-user" {
		t.Fatalf("user = %+v", user)
	}
	if fake.linkHits != 1 {
		t.Fatalf("免密链接请求次数 = %d", fake.linkHits)
	}
	if cookie := client.currentCookie(); cookie != "fresh-sid" {
		t.Fatalf("会话未更新: %q", cookie)
	}
}

// 密码错时门户给 alert，必须原样带回且不误判成功。
func TestSSOLoginWrongPassword(t *testing.T) {
	fake := newFakeSSO(t, "fixture-user", "right-pw")
	client := fake.client(t, "wrong-pw")

	_, err := client.Login(context.Background())
	if !errors.Is(err, ErrLoginRequired) {
		t.Fatalf("want ErrLoginRequired, got %v", err)
	}
	if !strings.Contains(err.Error(), "用户或密码错") {
		t.Fatalf("错误信息应包含门户原文: %v", err)
	}
	if fake.linkHits != 0 {
		t.Fatal("登录失败后不应再请求免密链接")
	}
}

// main.php 里没有禅道入口（没有权限）时要明确报错。
func TestSSOLoginWithoutZenTaoEntry(t *testing.T) {
	zentao := httptest.NewServer(http.NotFoundHandler())
	defer zentao.Close()
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sign_in.php":
			io.WriteString(w, "<html>ok</html>")
		case "/main.php":
			io.WriteString(w, "<dl><dd>其他系统</dd></dl>")
		default:
			io.WriteString(w, "<html></html>")
		}
	}))
	defer portal.Close()

	client, _ := NewClientFromURL(zentao.URL+"/pro", Config{
		AuthMode: "sso", Username: "u", Password: "p", SSOPortal: portal.URL,
	})
	_, err := client.Login(context.Background())
	if err == nil || !strings.Contains(err.Error(), "禅道入口") {
		t.Fatalf("want 禅道入口 error, got %v", err)
	}
}

// 免密链接没带回 zentaosid 时要报错，不能拿空会话继续。
func TestSSOLoginWithoutSessionCookie(t *testing.T) {
	zentao := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<html>no cookie</html>")
	}))
	defer zentao.Close()
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sign_in.php":
			io.WriteString(w, "<html>ok</html>")
		case "/main.php":
			io.WriteString(w, `<a href="/other_system/zentao.php?userName=u&passWord=p">禅道</a>`)
		default:
			io.WriteString(w, "<html></html>")
		}
	}))
	defer portal.Close()

	client, _ := NewClientFromURL(zentao.URL+"/pro", Config{
		AuthMode: "sso", Username: "u", Password: "p", SSOPortal: portal.URL,
	})
	_, err := client.Login(context.Background())
	if err == nil || !strings.Contains(err.Error(), "zentaosid") {
		t.Fatalf("want zentaosid error, got %v", err)
	}
}

func TestSSOLoginRequiresCredentials(t *testing.T) {
	client, _ := NewClientFromURL("https://zentao.example/pro", Config{AuthMode: "sso"})
	if _, err := client.Login(context.Background()); err == nil {
		t.Fatal("缺少账号密码必须报错")
	}
}

// 相对链接要按门户地址补全（main.php 里可能写相对路径）。
func TestSSOLinkResolvedAgainstPortal(t *testing.T) {
	zentao := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/pro/user-login") {
			http.SetCookie(w, &http.Cookie{Name: "zentaosid", Value: "sid-rel", Path: "/"})
			io.WriteString(w, "<html>ok</html>")
			return
		}
		io.WriteString(w, profileBody())
	}))
	defer zentao.Close()

	var linkHits int
	var portal *httptest.Server
	portal = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sign_in.php":
			io.WriteString(w, "<html>ok</html>")
		case "/main.php":
			io.WriteString(w, `<a href="other_system/zentao.php?userName=u&passWord=p">禅道</a>`)
		case "/other_system/zentao.php":
			linkHits++
			http.Redirect(w, r, zentao.URL+"/pro/user-login-x.html?account=u&password=portal-token", http.StatusFound)
		default:
			io.WriteString(w, "<html></html>")
		}
	}))
	defer portal.Close()

	client, _ := NewClientFromURL(zentao.URL+"/pro", Config{
		AuthMode: "sso", Username: "u", Password: "p", SSOPortal: portal.URL,
		RequestTimeout: 5 * time.Second,
	})
	if _, err := client.Login(context.Background()); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if linkHits != 1 {
		t.Fatalf("相对链接没有被解析到门户上，hits=%d", linkHits)
	}
}
