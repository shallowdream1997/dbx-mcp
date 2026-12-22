package zentao

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// formControl 是一个将被提交的字段。option 保存 select 的全部候选，供选项接口使用。
type formControl struct {
	name    string
	options []Option
	values  []string
}

// Form 是可回放的表单：保留原表单全部成功控件，调用方只覆盖自己关心的字段。
type Form struct {
	Path      string
	Fields    []formControl
	Multipart bool
}

// ParseForm 在页面里找到包含 marker 字段的那张表单（marker 忽略末尾的 []）。
func ParseForm(page []byte, marker string) (*Form, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, fmt.Errorf("%w: 禅道表单解析失败: %v", ErrUpstream, err)
	}
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Data != "form" {
			continue
		}
		enc, _ := nodeAttr(node, "enctype")
		form := &Form{Multipart: strings.EqualFold(enc, "multipart/form-data")}
		for el := range node.Descendants() {
			if el.Type != html.ElementNode {
				continue
			}
			if control, ok := parseFormControl(el); ok {
				form.Fields = append(form.Fields, control)
			}
		}
		if form.Has(marker) {
			return form, nil
		}
	}
	return nil, fmt.Errorf("%w: 未获得禅道操作表单，请检查权限和登录状态", ErrUpstream)
}

func nodeAttr(node *html.Node, key string) (string, bool) {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val, true
		}
	}
	return "", false
}

func nodeText(node *html.Node) string {
	var value strings.Builder
	for el := range node.Descendants() {
		if el.Type == html.TextNode {
			value.WriteString(el.Data)
		}
	}
	return value.String()
}

func parseFormControl(node *html.Node) (formControl, bool) {
	name, _ := nodeAttr(node, "name")
	control := formControl{name: name}
	if _, disabled := nodeAttr(node, "disabled"); name == "" || disabled {
		return control, false
	}
	switch node.Data {
	case "input":
		value, supplied := nodeAttr(node, "value")
		kind, _ := nodeAttr(node, "type")
		switch strings.ToLower(kind) {
		case "file", "button", "submit", "image", "reset":
			return control, false
		case "checkbox", "radio":
			if !supplied {
				value = "on"
			}
			_, checked := nodeAttr(node, "checked")
			control.options = []Option{{Value: value, Label: value, Selected: &checked}}
			if !checked {
				return control, true
			}
		}
		control.values = []string{value}
	case "textarea":
		control.values = []string{nodeText(node)}
	case "select":
		_, multiple := nodeAttr(node, "multiple")
		for option := range node.Descendants() {
			if option.Type != html.ElementNode || option.Data != "option" {
				continue
			}
			if _, disabled := nodeAttr(option, "disabled"); disabled {
				continue
			}
			if option.Parent.Data == "optgroup" {
				if _, disabled := nodeAttr(option.Parent, "disabled"); disabled {
					continue
				}
			}
			label := strings.TrimSpace(nodeText(option))
			value, ok := nodeAttr(option, "value")
			if !ok {
				value = label
			}
			_, selected := nodeAttr(option, "selected")
			control.options = append(control.options, Option{Value: value, Label: label, Selected: &selected})
			if selected {
				control.values = append(control.values, value)
			}
		}
		if !multiple && len(control.values) == 0 && len(control.options) > 0 {
			*control.options[0].Selected = true
			control.values = []string{control.options[0].Value}
		}
	default:
		return control, false
	}
	return control, true
}

func (f *Form) fieldName(key string) string {
	for _, candidate := range []string{key, key + "[]"} {
		for _, control := range f.Fields {
			if control.name == candidate {
				return candidate
			}
		}
	}
	return ""
}

func (f *Form) ControlValue(key string) []string {
	name := f.fieldName(key)
	var result []string
	for _, c := range f.Fields {
		if c.name == name {
			result = append(result, c.values...)
		}
	}
	return result
}

func (f *Form) Has(key string) bool { return f.fieldName(key) != "" }

func (f *Form) Choices(key string) []Option {
	name := f.fieldName(key)
	result := []Option{}
	for _, c := range f.Fields {
		if c.name == name {
			result = append(result, c.options...)
		}
	}
	return result
}

func (f *Form) checkboxValues(key string) []string {
	var values []string
	for _, choice := range f.Choices(key) {
		values = append(values, choice.Value)
	}
	return values
}

// Set replaces every successful value for the rendered name, including repeated checkboxes.
func (f *Form) Set(key string, values []string) {
	name := f.fieldName(key)
	if name == "" {
		f.Fields = append(f.Fields, formControl{name: key, values: append([]string(nil), values...)})
		return
	}
	assigned := false
	for i := range f.Fields {
		if f.Fields[i].name != name {
			continue
		}
		f.Fields[i].values = nil
		if !assigned {
			f.Fields[i].values = append([]string(nil), values...)
			assigned = true
		}
	}
}

func (f *Form) SetIfPresent(key string, values []string) {
	if f.Has(key) {
		f.Set(key, values)
	}
}

func (f *Form) SetField(key string, values []string) error {
	if !f.Has(key) {
		for _, v := range values {
			if v != "" && v != "0" {
				return fmt.Errorf("%w: 禅道表单没有字段 %s，请重新打开表单", ErrInvalidParam, key)
			}
		}
		return nil
	}
	f.Set(key, values)
	return nil
}

func (f *Form) require(keys ...string) error {
	for _, key := range keys {
		found := false
		for _, v := range f.ControlValue(key) {
			if strings.TrimSpace(v) != "" {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: 缺少禅道字段 %s", ErrInvalidParam, key)
		}
	}
	return nil
}

func (s *Session) postRenderedForm(ctx context.Context, form *Form) ([]byte, error) {
	contentType := "application/x-www-form-urlencoded"
	var body []byte
	if form.Multipart {
		var err error
		contentType, body, err = form.EncodeMultipart()
		if err != nil {
			return nil, err
		}
	} else {
		body = []byte(form.Values().Encode())
	}
	return s.Client.postEncoded(ctx, form.Path, contentType, body)
}

// Values 把当前字段展开成提交用的键值对。
func (f *Form) Values() url.Values {
	values := url.Values{}
	for _, control := range f.Fields {
		for _, value := range control.values {
			values.Add(control.name, value)
		}
	}
	return values
}

// EncodeMultipart 按表单的 enctype 生成请求体；没有文件字段时也走 multipart，
// 与浏览器提交保持一致。
func (f *Form) EncodeMultipart() (string, []byte, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, control := range f.Fields {
		for _, value := range control.values {
			if err := writer.WriteField(control.name, value); err != nil {
				return "", nil, fmt.Errorf("%w: %v", ErrUpstream, err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	return writer.FormDataContentType(), buffer.Bytes(), nil
}
