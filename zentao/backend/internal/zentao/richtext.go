package zentao

import (
	"regexp"
	"strings"
)

// ZenTao stores 复现步骤 / 版本描述 as HTML and renders them as-is, so plain
// text submitted through MCP would lose every newline. Anything that already
// looks like markup is passed through untouched.
var htmlTagPattern = regexp.MustCompile(`(?i)<(p|br|div|ul|ol|li|table|thead|tbody|tr|td|th|pre|code|strong|b|em|i|u|s|h[1-6]|blockquote|hr|a|img|span)\b[^>]*>`)

// NormalizeRichText keeps markup as-is and turns plain text into paragraphs.
func NormalizeRichText(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || htmlTagPattern.MatchString(trimmed) {
		return trimmed
	}
	blocks := blankLinePattern.Split(trimmed, -1)
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		escaped := escapeHTML(block)
		parts = append(parts, "<p>"+strings.ReplaceAll(escaped, "\n", "<br>")+"</p>")
	}
	return strings.Join(parts, "")
}

var blankLinePattern = regexp.MustCompile(`\n[ \t]*\n+`)

func escapeHTML(value string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return replacer.Replace(value)
}
