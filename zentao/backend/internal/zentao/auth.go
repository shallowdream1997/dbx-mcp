package zentao

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

func md5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

// Validate checks the current session and returns the signed-in user.
func (c *Client) Validate(ctx context.Context) (User, error) {
	data, err := c.Get(ctx, "my-profile.json")
	if err != nil {
		return User{}, err
	}
	var page struct {
		User User `json:"user"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return User{}, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	if page.User.Account == "" {
		return User{}, ErrLoginRequired
	}
	page.User.RealName = htmlText(page.User.RealName)
	return page.User, nil
}

// Login signs in. Cookie mode only validates the imported cookie; password mode
// performs ZenTao's rand + md5(md5(pwd)+rand) form login; sso mode goes through
// the login centre's password-less entry to fetch a fresh zentaosid.
func (c *Client) Login(ctx context.Context) (User, error) {
	if c.cfg.AuthMode == "sso" {
		return c.loginViaSSO(ctx)
	}
	if c.cfg.AuthMode != "password" {
		return c.Validate(ctx)
	}
	if c.cfg.Username == "" || c.cfg.Password == "" {
		return User{}, fmt.Errorf("%w: username and password are required", ErrInvalidParam)
	}
	randValue, err := c.fetchRand(ctx)
	if err != nil {
		return User{}, err
	}
	form := url.Values{}
	form.Set("account", c.cfg.Username)
	form.Set("password", md5Hex(md5Hex(c.cfg.Password)+randValue))
	form.Set("keepLogin", "on")
	form.Set("referer", c.Base()+"/")
	body, err := c.postFormRaw(ctx, "user-login.json", form)
	if err != nil {
		return User{}, err
	}
	if strings.Contains(string(body), "user-login") {
		return User{}, ErrLoginRequired
	}
	return c.Validate(ctx)
}

func (c *Client) fetchRand(ctx context.Context) (string, error) {
	if data, err := c.Get(ctx, "user-login.json"); err == nil {
		var page map[string]json.RawMessage
		if json.Unmarshal(data, &page) == nil {
			for _, key := range []string{"rand", "verifyRand"} {
				var text string
				if json.Unmarshal(page[key], &text) == nil && text != "" {
					return text, nil
				}
				var number json.Number
				if json.Unmarshal(page[key], &number) == nil && number != "" {
					return number.String(), nil
				}
			}
		}
	}
	body, err := c.getRaw(ctx, "user-login.html")
	if err != nil {
		return "", err
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err == nil {
		for n := range doc.Descendants() {
			if n.Type == html.ElementNode && n.Data == "input" {
				name, _ := nodeAttr(n, "name")
				id, _ := nodeAttr(n, "id")
				if value, _ := nodeAttr(n, "value"); value != "" && (name == "verifyRand" || id == "verifyRand") {
					return value, nil
				}
			}
		}
	}
	return "", fmt.Errorf("%w: login page has no verifyRand", ErrUpstream)
}
