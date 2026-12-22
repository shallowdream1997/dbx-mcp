package zentao

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// Option is one <option> from a ZenTao form.
type Option struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	Selected *bool  `json:"selected,omitempty"`
}

// BugFormOptions mirrors the enums the new-bug form offers, so the workbench
// never hardcodes product-specific bug types.
type BugFormOptions struct {
	Types      []Option `json:"types"`
	Severities []Option `json:"severities"`
	Priorities []Option `json:"priorities"`
	Modules    []Option `json:"modules"`
	Projects   []Option `json:"projects"`
	OS         []Option `json:"os"`
	// OSByType tells callers which 操作系统 value each bug type implies, so
	// they can omit os on create/edit.
	OSByType     map[string]string `json:"osByType,omitempty"`
	Browsers     []Option          `json:"browsers"`
	Stories      []Option          `json:"stories"`
	Tasks        []Option          `json:"tasks"`
	MailTos      []Option          `json:"mailTos"`
	DefaultBuild string            `json:"defaultBuild"`
}

var (
	selectPattern = regexp.MustCompile(`(?s)<select[^>]*name=['"]([^'"]+)['"][^>]*>(.*?)</select>`)
	optionPattern = regexp.MustCompile(`(?s)<option[^>]*value=['"]([^'"]*)['"][^>]*>(.*?)</option>`)
)

func capOptions(options []Option, limit int) []Option {
	if len(options) <= limit {
		return options
	}
	return options[:limit]
}

func parseSelects(body []byte) map[string][]Option {
	result := map[string][]Option{}
	for _, match := range selectPattern.FindAllSubmatch(body, -1) {
		name := string(match[1])
		options := make([]Option, 0, 8)
		for _, item := range optionPattern.FindAllSubmatch(match[2], -1) {
			label := strings.TrimSpace(htmlText(stripTags(string(item[2]))))
			options = append(options, Option{Value: string(item[1]), Label: label})
		}
		// Some forms render an empty template select with the same name; keep
		// the richest one instead of letting the last (empty) win.
		if len(options) >= len(result[name]) {
			result[name] = options
		}
	}
	return result
}

func stripTags(value string) string {
	var builder strings.Builder
	depth := 0
	for _, character := range value {
		switch character {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				builder.WriteRune(character)
			}
		}
	}
	return builder.String()
}

// TestTaskFormOptions mirrors the "提交测试" form enums.
type TestTaskFormOptions struct {
	Projects   []Option `json:"projects"`
	Builds     []Option `json:"builds"`
	Owners     []Option `json:"owners"`
	Priorities []Option `json:"priorities"`
}

// TestTaskFormOptions loads (and caches) the create-test-task form enums.
func (s *Session) TestTaskFormOptions(ctx context.Context, productID int) (TestTaskFormOptions, error) {
	if productID <= 0 {
		return TestTaskFormOptions{}, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	s.optionsMu.Lock()
	if cached, ok := s.testOptionsCache[productID]; ok {
		s.optionsMu.Unlock()
		return cached, nil
	}
	s.optionsMu.Unlock()

	var body []byte
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		body, fetchErr = s.Client.GetHTML(inner, fmt.Sprintf("testtask-create-%d.html", productID))
		return fetchErr
	})
	if err != nil {
		return TestTaskFormOptions{}, err
	}
	selects := parseSelects(body)
	builds := selects["build"]
	if len(builds) > 300 {
		builds = builds[:300]
	}
	options := TestTaskFormOptions{
		Projects:   selects["project"],
		Builds:     builds,
		Owners:     selects["owner"],
		Priorities: selects["pri"],
	}
	s.optionsMu.Lock()
	if s.testOptionsCache == nil {
		s.testOptionsCache = map[int]TestTaskFormOptions{}
	}
	s.testOptionsCache[productID] = options
	s.optionsMu.Unlock()
	return options, nil
}

// BugFormOptions loads (and caches) the create-bug form enums for one product.
func (s *Session) BugFormOptions(ctx context.Context, productID int) (BugFormOptions, error) {
	if productID <= 0 {
		return BugFormOptions{}, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	s.optionsMu.Lock()
	if cached, ok := s.optionsCache[productID]; ok {
		s.optionsMu.Unlock()
		return cached, nil
	}
	s.optionsMu.Unlock()

	var body []byte
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		body, fetchErr = s.Client.GetHTML(inner, fmt.Sprintf("bug-create-%d-0-0.html", productID))
		return fetchErr
	})
	if err != nil {
		return BugFormOptions{}, err
	}
	selects := parseSelects(body)
	options := BugFormOptions{
		Types:      selects["type"],
		Severities: selects["severity"],
		Priorities: selects["pri"],
		Modules:    selects["module"],
		Projects:   selects["project"],
		OS:         selects["os"],
		OSByType:   bugOSByType(selects["os"]),
		Browsers:   selects["browser"],
		Stories:    capOptions(selects["story"], 200),
		Tasks:      selects["task"],
		MailTos:    selects["mailto[]"],
	}
	for _, option := range selects["openedBuild[]"] {
		if option.Value == "trunk" {
			options.DefaultBuild = "trunk"
			break
		}
	}
	if options.DefaultBuild == "" && len(selects["openedBuild[]"]) > 0 {
		options.DefaultBuild = selects["openedBuild[]"][0].Value
	}
	if options.DefaultBuild == "" {
		options.DefaultBuild = "trunk"
	}
	s.optionsMu.Lock()
	if s.optionsCache == nil {
		s.optionsCache = map[int]BugFormOptions{}
	}
	s.optionsCache[productID] = options
	s.optionsMu.Unlock()
	return options, nil
}

// Builds returns the build list for a product (projectID=0) or one project.
func (s *Session) Builds(ctx context.Context, productID, projectID int) ([]Option, error) {
	if productID <= 0 {
		return nil, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	key := fmt.Sprintf("%d-%d", productID, projectID)
	s.optionsMu.Lock()
	if cached, ok := s.buildsCache[key]; ok {
		s.optionsMu.Unlock()
		return cached, nil
	}
	s.optionsMu.Unlock()

	var path string
	if projectID > 0 {
		path = fmt.Sprintf("build-ajaxGetProjectBuilds-%d-%d-openedBuild-0-0-0-1.html", projectID, productID)
	} else {
		path = fmt.Sprintf("build-ajaxGetProductBuilds-%d-openedBuild-0-0-1.html", productID)
	}
	var body []byte
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		body, fetchErr = s.Client.GetHTML(inner, path)
		return fetchErr
	})
	if err != nil {
		return nil, err
	}
	selects := parseSelects(body)
	options := selects["openedBuild[]"]
	if len(options) == 0 {
		options = selects["openedBuild"]
	}
	if len(options) > 1000 {
		options = options[:1000]
	}
	s.optionsMu.Lock()
	if s.buildsCache == nil {
		s.buildsCache = map[string][]Option{}
	}
	s.buildsCache[key] = options
	s.optionsMu.Unlock()
	return options, nil
}

// Tasks returns the task list of one project for the bug form's 相关任务 field.
func (s *Session) Tasks(ctx context.Context, projectID, taskID int) ([]Option, error) {
	if projectID <= 0 {
		return nil, fmt.Errorf("%w: projectId", ErrInvalidParam)
	}
	key := fmt.Sprintf("tasks-%d", projectID)
	s.optionsMu.Lock()
	if cached, ok := s.buildsCache[key]; ok {
		s.optionsMu.Unlock()
		return cached, nil
	}
	s.optionsMu.Unlock()
	var body []byte
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		body, fetchErr = s.Client.GetHTML(inner, fmt.Sprintf("task-ajaxGetProjectTasks-%d-%d.html", projectID, taskID))
		return fetchErr
	})
	if err != nil {
		return nil, err
	}
	options := parseSelects(body)["task"]
	s.optionsMu.Lock()
	if s.buildsCache == nil {
		s.buildsCache = map[string][]Option{}
	}
	s.buildsCache[key] = options
	s.optionsMu.Unlock()
	return options, nil
}
