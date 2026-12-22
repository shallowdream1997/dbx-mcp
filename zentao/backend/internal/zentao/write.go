package zentao

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// ErrReadOnly is returned when a write is attempted on a read-only connection.
var ErrReadOnly = fmt.Errorf("%w: read-only mode", ErrForbidden)

var (
	resolutionValues = map[string]bool{
		"bydesign": true, "duplicate": true, "external": true, "fixed": true,
		"notrepro": true, "postponed": true, "willnotfix": true,
	}
	bugTypePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	locatePattern  = regexp.MustCompile(`bug-view-(\d+)`)
	alertPattern   = regexp.MustCompile(`(?s)alert\('([\s\S]*?)'\)`)
)

// CreateBugInput is the payload for zentao/bug/create.
type CreateBugInput struct {
	ProductID   int
	ModuleID    int
	ProjectID   int
	Title       string
	Severity    int
	Pri         int
	Type        string
	Steps       string
	AssignedTo  string
	OpenedBuild string
	OS          string
	Browser     string
	Keywords    string
	Deadline    string
	StoryID     int
	TaskID      int
	MailTo      string
}

// WriteResult reports what ZenTao said after a write.
type WriteResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
	BugID   int    `json:"bugId,omitempty"`
}

func (s *Session) guardWrite() error {
	if s.Config.ReadOnly {
		return ErrReadOnly
	}
	return nil
}

func (s *Session) postAction(ctx context.Context, path string, form url.Values) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	data, err := s.Client.postFormRaw(ctx, path, form)
	if err != nil {
		return WriteResult{}, err
	}
	return parseWritePayload(data, path)
}

func parseWritePayload(data []byte, path string) (WriteResult, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return WriteResult{OK: true}, nil
	}
	// ZenTao answers some successful AJAX writes with an HTML redirect script
	// instead of JSON. Treat that as success unless it is a login/deny page.
	if strings.HasPrefix(trimmed, "<") {
		lower := strings.ToLower(trimmed)
		if strings.Contains(lower, "user-login") {
			return WriteResult{}, ErrLoginRequired
		}
		if strings.Contains(lower, "user-deny") {
			return WriteResult{}, ErrForbidden
		}
		// Validation failures come back as <script>alert('...')</script>.
		if match := alertPattern.FindStringSubmatch(trimmed); len(match) == 2 {
			message := strings.ReplaceAll(match[1], "\\n", "；")
			if message == "" {
				message = "禅道拒绝了这次操作"
			}
			return WriteResult{}, fmt.Errorf("%w: %s", ErrUpstream, message)
		}
		result := WriteResult{OK: true}
		if match := locatePattern.FindStringSubmatch(trimmed); len(match) == 2 {
			result.BugID = asInt(match[1])
		}
		return result, nil
	}
	var payload struct {
		Result  string          `json:"result"`
		Status  string          `json:"status"`
		Message json.RawMessage `json:"message"`
		ErrMsg  string          `json:"errmsg"`
		Locate  string          `json:"locate"`
		Data    string          `json:"data"`
	}
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		// A non-JSON body on a write is usually a server-side error page.
		if strings.HasPrefix(trimmed, "<") {
			return WriteResult{}, fmt.Errorf("%w: unexpected HTML response from %s", ErrUpstream, path)
		}
		return WriteResult{}, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	result := WriteResult{OK: payload.Result == "success" || payload.Status == "success", Message: messageText(payload.Message)}
	if payload.ErrMsg != "" {
		result.Message = payload.ErrMsg
	}
	if match := locatePattern.FindStringSubmatch(payload.Locate); len(match) == 2 {
		result.BugID = asInt(match[1])
	}
	if !result.OK {
		if result.Message == "" {
			result.Message = "禅道拒绝了这次操作"
		}
		return result, fmt.Errorf("%w: %s", ErrUpstream, result.Message)
	}
	return result, nil
}

// messageText accepts both a plain string and ZenTao's per-field validation
// object ({"title":["不能为空"]}) and flattens it for the caller.
func messageText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var fields map[string][]string
	if err := json.Unmarshal(raw, &fields); err == nil {
		parts := make([]string, 0, len(fields))
		for field, messages := range fields {
			parts = append(parts, field+": "+strings.Join(messages, "; "))
		}
		sort.Strings(parts)
		return strings.Join(parts, "；")
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return strings.Join(list, "；")
	}
	return string(raw)
}

// CreateBug posts the new-bug form.
func (s *Session) CreateBug(ctx context.Context, input CreateBugInput) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	if input.ProductID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	if strings.TrimSpace(input.Title) == "" || len(input.Title) > 500 {
		return WriteResult{}, fmt.Errorf("%w: title", ErrInvalidParam)
	}
	if input.Severity < 0 || input.Severity > 4 || input.Pri < 0 || input.Pri > 4 {
		return WriteResult{}, fmt.Errorf("%w: severity or pri", ErrInvalidParam)
	}
	if input.ProjectID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: projectId is required", ErrInvalidParam)
	}
	if input.ModuleID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: moduleId is required", ErrInvalidParam)
	}
	if !bugTypePattern.MatchString(input.Type) {
		return WriteResult{}, fmt.Errorf("%w: type", ErrInvalidParam)
	}
	if len(input.Steps) > 200_000 {
		return WriteResult{}, fmt.Errorf("%w: steps too long", ErrInvalidParam)
	}
	// 操作系统在本实例上是问题大类，与 bug 类型一一对应；类型已知时无需调用方重复填写。
	os := strings.TrimSpace(input.OS)
	if os == "" {
		os = ResolveBugOS(input.Type)
	}
	if os == "" {
		return WriteResult{}, fmt.Errorf("%w: os is required", ErrInvalidParam)
	}
	if strings.TrimSpace(input.OpenedBuild) == "" {
		return WriteResult{}, fmt.Errorf("%w: openedBuild is required", ErrInvalidParam)
	}
	build := input.OpenedBuild
	moduleID := input.ModuleID
	if moduleID < 0 {
		moduleID = 0
	}
	path := fmt.Sprintf("bug-create-%d-0-%d.html?onlyBody=yes", input.ProductID, moduleID)
	form := url.Values{}
	form.Set("product", Itoa(input.ProductID))
	form.Set("module", Itoa(moduleID))
	form.Set("project", Itoa(input.ProjectID))
	form.Set("openedBuild[]", build)
	form.Set("title", strings.TrimSpace(input.Title))
	form.Set("severity", Itoa(input.Severity))
	form.Set("pri", Itoa(input.Pri))
	form.Set("type", input.Type)
	form.Set("steps", NormalizeRichText(input.Steps))
	if input.AssignedTo != "" {
		form.Set("assignedTo", input.AssignedTo)
	}
	form.Set("os", os)
	if input.Browser != "" {
		form.Set("browser", input.Browser)
	}
	if input.Keywords != "" {
		form.Set("keywords", input.Keywords)
	}
	result, err := s.postAction(ctx, path, form)
	if err != nil {
		return result, err
	}
	if result.BugID == 0 {
		result.BugID = s.lookupBugByTitle(ctx, input.ProductID, strings.TrimSpace(input.Title))
	}
	// ZenTao's create handler drops some optional fields (story, deadline,
	// keywords, os, browser) on this instance; the edit form persists them.
	if result.BugID > 0 && (input.StoryID > 0 || input.TaskID > 0 || input.Deadline != "" ||
		input.Keywords != "" || input.OS != "" || input.Browser != "") {
		_, editErr := s.EditBug(ctx, EditBugInput{
			BugID:       result.BugID,
			ProductID:   input.ProductID,
			ModuleID:    input.ModuleID,
			ProjectID:   input.ProjectID,
			StoryID:     input.StoryID,
			TaskID:      input.TaskID,
			Title:       input.Title,
			Severity:    input.Severity,
			Pri:         input.Pri,
			Type:        input.Type,
			Status:      "active",
			Steps:       input.Steps,
			AssignedTo:  input.AssignedTo,
			OpenedBuild: firstNonEmpty(input.OpenedBuild, "trunk"),
			Deadline:    input.Deadline,
			OS:          os,
			Browser:     input.Browser,
			Keywords:    input.Keywords,
		})
		if editErr != nil {
			result.Message = "已创建，但可选字段补充失败：" + editErr.Error()
		}
	}
	return result, nil
}

// lookupBugByTitle resolves the id of a just-created bug when ZenTao does not
// return a locate URL. Best effort: failures leave the id at zero.
func (s *Session) lookupBugByTitle(ctx context.Context, productID int, title string) int {
	if productID <= 0 || title == "" {
		return 0
	}
	page, err := s.Bugs(ctx, BugQuery{ProductID: productID, BrowseType: "all", OrderBy: "id_desc", Page: 1, PageSize: 5})
	if err != nil {
		return 0
	}
	for _, bug := range page.Items {
		if bug.Title == title {
			return bug.ID
		}
	}
	return 0
}

// ResolveBug requires resolution and resolved build, mirroring the form.
func (s *Session) ResolveBug(ctx context.Context, bugID int, resolution, resolvedBuild, resolvedDate, assignedTo, comment string, duplicateBug int) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	if bugID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: bugId", ErrInvalidParam)
	}
	if !resolutionValues[resolution] {
		return WriteResult{}, fmt.Errorf("%w: resolution", ErrInvalidParam)
	}
	if strings.TrimSpace(resolvedBuild) == "" {
		return WriteResult{}, fmt.Errorf("%w: resolvedBuild is required", ErrInvalidParam)
	}
	form := url.Values{}
	form.Set("resolution", resolution)
	form.Set("resolvedBuild", resolvedBuild)
	form.Set("resolvedDate", resolvedDate)
	form.Set("comment", comment)
	if assignedTo != "" {
		form.Set("assignedTo", assignedTo)
	}
	if duplicateBug > 0 {
		if duplicateBug == bugID {
			return WriteResult{}, fmt.Errorf("%w: duplicateBug cannot be the bug itself", ErrInvalidParam)
		}
		form.Set("duplicateBug", Itoa(duplicateBug))
	}
	return s.postAction(ctx, fmt.Sprintf("bug-resolve-%d.html?onlyBody=yes", bugID), form)
}

// CloseBug closes a bug.
func (s *Session) CloseBug(ctx context.Context, bugID int, comment string) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	if bugID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: bugId", ErrInvalidParam)
	}
	form := url.Values{}
	form.Set("comment", comment)
	return s.postAction(ctx, fmt.Sprintf("bug-close-%d.html?onlyBody=yes", bugID), form)
}

// AssignBug assigns a bug to another account.
func (s *Session) AssignBug(ctx context.Context, bugID int, assignedTo, comment string) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	if bugID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: bugId", ErrInvalidParam)
	}
	if strings.TrimSpace(assignedTo) == "" {
		return WriteResult{}, fmt.Errorf("%w: assignedTo", ErrInvalidParam)
	}
	form := url.Values{}
	form.Set("assignedTo", assignedTo)
	form.Set("comment", comment)
	return s.postAction(ctx, fmt.Sprintf("bug-assignTo-%d.html?onlyBody=yes", bugID), form)
}

// CreateTestTaskInput is the payload for zentao/testtask/create ("提交测试").
type CreateTestTaskInput struct {
	ProductID int
	ProjectID int
	BuildID   int
	Owner     string
	Pri       int
	Begin     string
	End       string
	Name      string
	Desc      string
}

// EditTestTaskInput is the payload for zentao/testtask/edit.
type EditTestTaskInput struct {
	CreateTestTaskInput
	TaskID int
	Status string
}

var testTaskStatuses = map[string]bool{"wait": true, "doing": true, "done": true, "blocked": true}

func buildTestTaskForm(input CreateTestTaskInput, status string) (url.Values, error) {
	if input.ProductID <= 0 || input.ProjectID <= 0 || input.BuildID <= 0 {
		return nil, fmt.Errorf("%w: productId/projectId/buildId are required", ErrInvalidParam)
	}
	if strings.TrimSpace(input.Name) == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidParam)
	}
	if strings.TrimSpace(input.Owner) == "" {
		return nil, fmt.Errorf("%w: owner is required", ErrInvalidParam)
	}
	if input.Begin == "" || input.End == "" {
		return nil, fmt.Errorf("%w: begin and end are required", ErrInvalidParam)
	}
	if status != "" && !testTaskStatuses[status] {
		return nil, fmt.Errorf("%w: status", ErrInvalidParam)
	}
	form := url.Values{}
	form.Set("product", Itoa(input.ProductID))
	form.Set("project", Itoa(input.ProjectID))
	form.Set("build", Itoa(input.BuildID))
	form.Set("owner", input.Owner)
	form.Set("pri", Itoa(input.Pri))
	form.Set("begin", input.Begin)
	form.Set("end", input.End)
	form.Set("name", strings.TrimSpace(input.Name))
	form.Set("desc", NormalizeRichText(input.Desc))
	if status != "" {
		form.Set("status", status)
	}
	return form, nil
}

// CreateTestTask submits a new test task ("提交测试").
func (s *Session) CreateTestTask(ctx context.Context, input CreateTestTaskInput) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	form, err := buildTestTaskForm(input, "")
	if err != nil {
		return WriteResult{}, err
	}
	path := fmt.Sprintf("testtask-create-%d.html?onlyBody=yes", input.ProductID)
	result, err := s.postAction(ctx, path, form)
	if err == nil && result.BugID == 0 {
		// Test tasks do not expose a locate id in every response; leave it zero.
	}
	return result, err
}

// EditTestTask updates a test task.
func (s *Session) EditTestTask(ctx context.Context, input EditTestTaskInput) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	if input.TaskID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: taskId", ErrInvalidParam)
	}
	form, err := buildTestTaskForm(input.CreateTestTaskInput, input.Status)
	if err != nil {
		return WriteResult{}, err
	}
	return s.postAction(ctx, fmt.Sprintf("testtask-edit-%d.html?onlyBody=yes", input.TaskID), form)
}

// TestTaskState moves a test task through start/block/close.
func (s *Session) TestTaskState(ctx context.Context, taskID int, action, comment string) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	if taskID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: taskId", ErrInvalidParam)
	}
	var method string
	switch action {
	case "start":
		method = "testtask-start"
	case "block":
		method = "testtask-block"
		if strings.TrimSpace(comment) == "" {
			return WriteResult{}, fmt.Errorf("%w: block requires a comment", ErrInvalidParam)
		}
	case "close":
		method = "testtask-close"
	case "activate":
		method = "testtask-activate"
	default:
		return WriteResult{}, fmt.Errorf("%w: action", ErrInvalidParam)
	}
	form := url.Values{}
	form.Set("comment", comment)
	return s.postAction(ctx, fmt.Sprintf("%s-%d.html?onlyBody=yes", method, taskID), form)
}

// EditBugInput mirrors the fields the edit-bug form submits.
type EditBugInput struct {
	BugID         int
	ProductID     int
	ModuleID      int
	ProjectID     int
	PlanID        int
	StoryID       int
	TaskID        int
	Title         string
	Severity      int
	Pri           int
	Type          string
	Status        string
	Steps         string
	AssignedTo    string
	OpenedBuild   string
	Deadline      string
	OS            string
	Browser       string
	Keywords      string
	Color         string
	Comment       string
	Resolution    string
	ResolvedBuild string
	ResolvedBy    string
	ResolvedDate  string
	ClosedBy      string
	ClosedDate    string
	DuplicateBug  int
}

var bugStatuses = map[string]bool{"active": true, "resolved": true, "closed": true}

// EditBug updates a bug using the full edit form.
func (s *Session) EditBug(ctx context.Context, input EditBugInput) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	if input.BugID <= 0 || input.ProductID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: bugId/productId", ErrInvalidParam)
	}
	if strings.TrimSpace(input.Title) == "" || len(input.Title) > 500 {
		return WriteResult{}, fmt.Errorf("%w: title", ErrInvalidParam)
	}
	if !bugTypePattern.MatchString(input.Type) {
		return WriteResult{}, fmt.Errorf("%w: type", ErrInvalidParam)
	}
	if input.Severity < 0 || input.Severity > 4 || input.Pri < 0 || input.Pri > 4 {
		return WriteResult{}, fmt.Errorf("%w: severity or pri", ErrInvalidParam)
	}
	if input.Status != "" && !bugStatuses[input.Status] {
		return WriteResult{}, fmt.Errorf("%w: status", ErrInvalidParam)
	}
	moduleID := input.ModuleID
	if moduleID < 0 {
		moduleID = 0
	}
	form := url.Values{}
	form.Set("product", Itoa(input.ProductID))
	form.Set("module", Itoa(moduleID))
	form.Set("project", Itoa(input.ProjectID))
	form.Set("plan", Itoa(input.PlanID))
	form.Set("story", Itoa(input.StoryID))
	form.Set("task", Itoa(input.TaskID))
	form.Set("title", strings.TrimSpace(input.Title))
	form.Set("severity", Itoa(input.Severity))
	form.Set("pri", Itoa(input.Pri))
	form.Set("type", input.Type)
	form.Set("status", input.Status)
	form.Set("steps", NormalizeRichText(input.Steps))
	form.Set("assignedTo", input.AssignedTo)
	form.Set("openedBuild[]", firstNonEmpty(input.OpenedBuild, "trunk"))
	form.Set("deadline", input.Deadline)
	// 与新建一致：未显式给 os 时按类型推导，避免编辑把该字段清空。
	os := strings.TrimSpace(input.OS)
	if os == "" {
		os = ResolveBugOS(input.Type)
	}
	form.Set("os", os)
	form.Set("browser", input.Browser)
	form.Set("keywords", input.Keywords)
	form.Set("color", input.Color)
	form.Set("comment", input.Comment)
	form.Set("resolution", input.Resolution)
	form.Set("resolvedBuild", input.ResolvedBuild)
	form.Set("resolvedBy", input.ResolvedBy)
	form.Set("resolvedDate", input.ResolvedDate)
	form.Set("closedBy", input.ClosedBy)
	form.Set("closedDate", input.ClosedDate)
	if input.DuplicateBug > 0 {
		form.Set("duplicateBug", Itoa(input.DuplicateBug))
	}
	return s.postAction(ctx, fmt.Sprintf("bug-edit-%d.html?onlyBody=yes", input.BugID), form)
}

// ConfirmBug confirms an unconfirmed bug.
func (s *Session) ConfirmBug(ctx context.Context, bugID int, comment, assignedTo string) (WriteResult, error) {
	if err := s.guardWrite(); err != nil {
		return WriteResult{}, err
	}
	if bugID <= 0 {
		return WriteResult{}, fmt.Errorf("%w: bugId", ErrInvalidParam)
	}
	form := url.Values{}
	form.Set("comment", comment)
	if assignedTo != "" {
		form.Set("assignedTo", assignedTo)
	}
	return s.postAction(ctx, fmt.Sprintf("bug-confirm-%d.html?onlyBody=yes", bugID), form)
}
