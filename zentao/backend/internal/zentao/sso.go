package zentao

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
)

// DefaultSSOPortal 是登录中心地址。
const DefaultSSOPortal = "http://alivpc.login.ux168.cn"

// main.php 里每个系统一条 <a href="...other_system/zentao.php?...">，那条链接
// 就是门户替用户签发的免密入口，直接请求即可换到 zentaosid。
var portalZentaoLink = regexp.MustCompile(`(?i)['"]([^'"<>]*other_system/zentao\.php[^'"<>]*)['"]`)
var portalAlert = regexp.MustCompile(`alert\('([^']*)'\)`)

// loginViaSSO 走登录中心：
//
//	GET  /index_entry.php     拿会话
//	POST /sign_in.php         账号密码登录
//	GET  /main.php            取该用户的禅道免密链接
//	GET  <免密链接>            禅道校验后下发 zentaosid
//
// 这条链路让会话失效可以自愈，不再需要人工重新粘贴 Cookie。
// 密码只发给登录中心，不写日志、不进返回值。
func (c *Client) loginViaSSO(ctx context.Context) (User, error) {
	if strings.TrimSpace(c.cfg.Username) == "" || c.cfg.Password == "" {
		return User{}, fmt.Errorf("%w: SSO 登录需要账号和密码", ErrInvalidParam)
	}
	portal := strings.TrimRight(strings.TrimSpace(c.cfg.SSOPortal), "/")
	if portal == "" {
		portal = DefaultSSOPortal
	}
	portalBase, err := url.Parse(portal + "/")
	if err != nil || (portalBase.Scheme != "http" && portalBase.Scheme != "https") || portalBase.Hostname() == "" ||
		portalBase.User != nil || portalBase.RawQuery != "" || portalBase.Fragment != "" {
		return User{}, fmt.Errorf("%w: 登录中心地址无效", ErrConfig)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return User{}, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	var entrySession string
	followEntry := false
	client := &http.Client{
		Jar:       jar,
		Timeout:   c.http.Timeout,
		Transport: c.http.Transport,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 7 || request.URL.User != nil ||
				(!sameOrigin(request.URL, portalBase) && !sameOrigin(request.URL, c.base)) ||
				(request.Method != http.MethodGet && !sameOrigin(request.URL, portalBase)) {
				return fmt.Errorf("%w: 登录中心跳转无效", ErrUpstream)
			}
			if followEntry && request.Response != nil {
				if id := responseSession(request.Response); id != "" {
					entrySession = id
				}
			}
			return nil
		},
	}

	// 1. 打开登录页，让门户先下发 PHPSESSID。
	if _, _, err := ssoGet(ctx, client, portal+"/index_entry.php"); err != nil {
		return User{}, err
	}

	// 2. 提交账号密码。
	form := url.Values{}
	form.Set("userName", c.cfg.Username)
	form.Set("password", c.cfg.Password)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, portal+"/sign_in.php", strings.NewReader(form.Encode()))
	if err != nil {
		return User{}, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Referer", portal+"/index_entry.php")
	request.Header.Set("User-Agent", ssoUserAgent)
	response, err := client.Do(request)
	if err != nil {
		return User{}, fmt.Errorf("%w: SSO 登录请求失败", ErrUpstream)
	}
	body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	response.Body.Close()
	if readErr != nil {
		return User{}, fmt.Errorf("%w: %v", ErrUpstream, readErr)
	}
	if match := portalAlert.FindSubmatch(body); len(match) == 2 && match[1] != nil {
		// 门户把失败原因放在 alert 里，原样带回给用户（例如「用户或密码错!」）。
		return User{}, fmt.Errorf("%w: %s", ErrLoginRequired, html.UnescapeString(string(match[1])))
	}

	// 3. 读 main.php，取这个账号的禅道免密链接。
	_, mainPage, err := ssoGet(ctx, client, portal+"/main.php")
	if err != nil {
		return User{}, err
	}
	match := portalZentaoLink.FindSubmatch(mainPage)
	if len(match) != 2 {
		return User{}, fmt.Errorf("%w: 登录中心没有返回禅道入口（可能没有禅道权限）", ErrLoginRequired)
	}
	link, err := url.Parse(html.UnescapeString(string(match[1])))
	if err != nil {
		return User{}, fmt.Errorf("%w: 禅道入口地址无法解析", ErrUpstream)
	}
	link = portalBase.ResolveReference(link)
	if !sameOrigin(link, portalBase) || link.User != nil || !strings.HasSuffix(link.Path, "/other_system/zentao.php") {
		return User{}, fmt.Errorf("%w: 禅道入口不属于登录中心", ErrConfig)
	}

	// 4. 请求免密链接，禅道会 302 到 user-login 并下发新会话。
	followEntry = true
	entryResponse, _, err := ssoGet(ctx, client, link.String())
	if err != nil {
		return User{}, err
	}
	session := responseSession(entryResponse)
	if session == "" {
		session = entrySession
	}
	profileURL, _ := url.Parse(c.urlFor("my-profile.json"))
	for _, cookie := range jar.Cookies(profileURL) {
		if cookie.Name == "zentaosid" && cookie.Value != "" {
			session = cookie.Value
			break
		}
	}
	if session == "" {
		return User{}, fmt.Errorf("%w: 禅道入口没有返回 zentaosid", ErrUpstream)
	}
	c.setSessionCookie(session)
	// 门户失败时禅道也可能给匿名会话，所以必须回读一次才知道成没成。
	return c.Validate(ctx)
}

func responseSession(r *http.Response) string {
	for _, cookie := range r.Cookies() {
		if cookie.Name == "zentaosid" && cookie.Value != "" && cookie.Value != "deleted" && cookie.MaxAge >= 0 {
			return cookie.Value
		}
	}
	return ""
}

const ssoUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36"

func ssoGet(ctx context.Context, client *http.Client, target string) (*http.Response, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	request.Header.Set("User-Agent", ssoUserAgent)
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: 请求登录中心失败", ErrUpstream)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	return response, body, nil
}

func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}
