package zentao

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// BuildOption 是「版本」下拉的一项，附带创建人/日期和已关联需求。
type BuildOption struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Builder  string `json:"builder,omitempty"`
	Date     string `json:"date,omitempty"`
	StoryIDs []int  `json:"storyIds"`
}

// StoryFormOptions 是创建需求表单的选项，随迭代变化。
type StoryFormOptions struct {
	Modules    []Option `json:"modules"`
	Plans      []Option `json:"plans"`
	Reviewers  []Option `json:"reviewers"`
	Priorities []Option `json:"priorities"`
	NoReview   bool     `json:"noReview"`
}

// CreateStoryInput 对应创建需求表单。
type CreateStoryInput struct {
	ProductID   int
	ProjectID   int
	ModuleID    int
	PlanID      int
	Title       string
	Priority    int
	NoReview    bool
	Reviewer    string
	Description string
	Acceptance  string
}

// CreateBuildInput 对应创建版本表单。
type CreateBuildInput struct {
	ProductID   int
	ProjectID   int
	Name        string
	Builder     string
	Date        string
	Description string
}

// ProjectBuilds 列出某迭代下的版本（只保留该产品的记录）。
func (s *Session) ProjectBuilds(ctx context.Context, productID, projectID int) ([]BuildOption, error) {
	if productID <= 0 || projectID <= 0 {
		return nil, fmt.Errorf("%w: productId/projectId", ErrInvalidParam)
	}
	data, err := s.get(ctx, fmt.Sprintf("project-build-%d.json", projectID))
	if err != nil {
		return nil, err
	}
	return parseBuildOptions(data, productID, projectID)
}

func parseBuildOptions(data json.RawMessage, productID, projectID int) ([]BuildOption, error) {
	var payload struct {
		Builds json.RawMessage `json:"builds"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	rows := asMapList(payload.Builds)
	if rows == nil {
		return nil, fmt.Errorf("%w: 禅道未返回迭代版本列表", ErrUpstream)
	}
	result := make([]BuildOption, 0, len(rows))
	for _, row := range rows {
		if asInt(row["product"]) != productID {
			continue
		}
		if v, ok := row["project"]; ok && v != nil && asInt(v) != projectID {
			continue
		}
		id := asInt(row["id"])
		name, ok := row["name"].(string)
		if id <= 0 || !ok || name == "" {
			return nil, fmt.Errorf("%w: 版本记录缺少有效编号或名称", ErrUpstream)
		}
		result = append(result, BuildOption{
			Value:    Itoa(id),
			Label:    name,
			ID:       id,
			Name:     name,
			Builder:  asString(rawField(row, "builder")),
			Date:     asString(rawField(row, "date")),
			StoryIDs: idList(rawField(row, "stories")),
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID > result[j].ID })
	return result, nil
}

func rawField(row map[string]any, key string) any {
	return row[key]
}

// idList 兼容 "2,4," / [2,4] / {"2":{...}} 三种形态。
func idList(raw any) []int {
	ids := []int{}
	switch value := raw.(type) {
	case string:
		for _, part := range strings.Split(value, ",") {
			if n := asInt(strings.TrimSpace(part)); n > 0 {
				ids = append(ids, n)
			}
		}
	case []any:
		for _, item := range value {
			if obj, ok := item.(map[string]any); ok {
				item = obj["id"]
			}
			if n := asInt(item); n > 0 {
				ids = append(ids, n)
			}
		}
	case map[string]any:
		for key, item := range value {
			n := 0
			if obj, ok := item.(map[string]any); ok {
				n = asInt(obj["id"])
			}
			if n <= 0 {
				n = asInt(key)
			}
			if n > 0 {
				ids = append(ids, n)
			}
		}
		sort.Ints(ids)
	}
	return ids
}

// storyFormHTML 读取创建需求表单；marker 取 title 可以跳过同页的自定义字段表单。
func (s *Session) getForm(ctx context.Context, path, marker string) (*Form, error) {
	var page []byte
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		page, fetchErr = s.Client.GetHTML(inner, path)
		return fetchErr
	})
	if err != nil {
		return nil, err
	}
	form, err := ParseForm(page, marker)
	if err != nil {
		return nil, err
	}
	form.Path = path
	return form, nil
}

// StoryFormOptions 读取创建需求表单的模块/计划/评审人/优先级。
func (s *Session) StoryFormOptions(ctx context.Context, productID, projectID int) (StoryFormOptions, error) {
	options := StoryFormOptions{Modules: []Option{}, Plans: []Option{}, Reviewers: []Option{}, Priorities: []Option{}}
	if productID <= 0 || projectID <= 0 {
		return options, fmt.Errorf("%w: productId/projectId", ErrInvalidParam)
	}
	form, err := s.getForm(ctx, fmt.Sprintf("story-create-%d-0-0-0-%d.html", productID, projectID), "title")
	if err != nil {
		return options, err
	}
	options.Modules = form.Choices("module")
	options.Plans = form.Choices("plan")
	options.Priorities = form.Choices("pri")
	for _, name := range []string{"assignedTo", "reviewer", "reviewers", "reviewedBy"} {
		if choices := form.Choices(name); len(choices) > 0 {
			options.Reviewers = choices
			break
		}
	}
	options.NoReview = len(form.ControlValue("needNotReview")) > 0
	return options, nil
}

// Retain the typed entry points for callers that already provide complete inputs.
func (s *Session) CreateStory(ctx context.Context, input CreateStoryInput) (map[string]any, error) {
	params := map[string]any{"productId": input.ProductID, "projectId": input.ProjectID, "moduleId": input.ModuleID, "planId": input.PlanID, "title": input.Title, "description": input.Description, "acceptance": input.Acceptance}
	if input.Priority != 0 {
		params["priority"] = input.Priority
	}
	if input.NoReview || input.Reviewer != "" {
		params["noReview"] = input.NoReview
		params["reviewer"] = input.Reviewer
	}
	return s.createProjectRecord(ctx, "story", params)
}

func (s *Session) CreateBuild(ctx context.Context, input CreateBuildInput) (map[string]any, error) {
	return s.createProjectRecord(ctx, "build", map[string]any{"productId": input.ProductID, "projectId": input.ProjectID, "name": input.Name, "builder": input.Builder, "date": input.Date, "description": input.Description})
}

// LinkStories 把需求关联到版本；已关联的需求会跳过，提交后回读校验。
func (s *Session) LinkStories(ctx context.Context, buildID int, storyIDs []int) (map[string]any, error) {
	if err := s.guardWrite(); err != nil {
		return nil, err
	}
	if buildID <= 0 || len(storyIDs) == 0 {
		return nil, fmt.Errorf("%w: buildId/storyIds", ErrInvalidParam)
	}
	before, err := s.buildStoryIDs(ctx, buildID)
	if err != nil {
		return nil, err
	}
	existing := map[int]bool{}
	for _, id := range before {
		existing[id] = true
	}
	missing := make([]int, 0, len(storyIDs))
	requested := make([]int, 0, len(storyIDs))
	for _, id := range storyIDs {
		if id <= 0 {
			return nil, fmt.Errorf("%w: storyIds", ErrInvalidParam)
		}
		requested = append(requested, id)
		if !existing[id] {
			missing = append(missing, id)
			existing[id] = true
		}
	}
	if len(missing) == 0 {
		return map[string]any{"ok": true, "verified": true, "alreadyLinked": true}, nil
	}
	form, err := s.getForm(ctx, fmt.Sprintf("build-linkStory-%d--0.html", buildID), "stories")
	if err != nil {
		return nil, err
	}
	values := make([]string, 0, len(missing))
	for _, id := range missing {
		values = append(values, Itoa(id))
	}
	if err := form.SetField("stories", values); err != nil {
		return nil, err
	}
	_, postErr, refused := s.postProjectForm(ctx, form)
	if refused {
		return nil, postErr
	}
	after, err := s.buildStoryIDs(ctx, buildID)
	if err != nil {
		if postErr != nil {
			return nil, postErr
		}
		return nil, fmt.Errorf("%w: 关联已提交，但回读版本详情失败，请刷新后核对", ErrUpstream)
	}
	linked := map[int]bool{}
	for _, id := range after {
		linked[id] = true
	}
	for _, id := range requested {
		if !linked[id] {
			if postErr != nil {
				return nil, postErr
			}
			return nil, fmt.Errorf("%w: 禅道已接受提交，但需求 #%d 未出现在版本关联中，请刷新后核对", ErrUpstream, id)
		}
	}
	return map[string]any{"ok": true, "verified": true}, nil
}

func (s *Session) buildStoryIDs(ctx context.Context, buildID int) ([]int, error) {
	data, err := s.get(ctx, fmt.Sprintf("build-view-%d.json", buildID))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Build   map[string]any `json:"build"`
		Stories any            `json:"stories"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	if asInt(asString(payload.Build["id"])) != buildID {
		return nil, fmt.Errorf("%w: 无法核对版本编号", ErrUpstream)
	}
	if raw, ok := payload.Build["stories"]; ok {
		return idList(raw), nil
	}
	if payload.Stories == nil {
		return nil, fmt.Errorf("%w: 版本详情缺少需求列表", ErrUpstream)
	}
	return idList(payload.Stories), nil
}
