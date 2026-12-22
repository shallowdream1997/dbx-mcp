package zentao

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

type BugQuery struct {
	ProductID  int
	BrowseType string
	ModuleID   int
	OrderBy    string
	Page       int
	PageSize   int
	RecTotal   int
}

type TaskQuery struct {
	ProductID int
	Scope     string
	Status    string
	OrderBy   string
	Page      int
	PageSize  int
	RecTotal  int
}

type CaseQuery struct {
	TaskID     int
	BrowseType string
	OrderBy    string
	Page       int
	PageSize   int
	RecTotal   int
}

type BugDetail struct {
	Bug         Bug               `json:"bug"`
	Users       map[string]string `json:"users"`
	Actions     []Action          `json:"actions"`
	ModulePath  []Module          `json:"modulePath"`
	ProductName string            `json:"productName"`
}

type StoryRef struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type TestTaskDetail struct {
	Task        TestTask          `json:"task"`
	Users       map[string]string `json:"users"`
	Stories     []StoryRef        `json:"stories"`
	Bugs        []Bug             `json:"bugs"`
	ProductName string            `json:"productName,omitempty"`
	Desc        string            `json:"desc,omitempty"`
	MailTo      string            `json:"mailto,omitempty"`
}

var bugBrowseTypes = map[string]bool{
	"all": true, "unclosed": true, "unconfirmed": true, "unresolved": true,
	"toclosed": true, "assigntome": true, "openedbyme": true, "resolvedbyme": true,
	"assignnotnull": true, "longlifebugs": true, "postponedbugs": true,
	"overduebugs": true, "needconfirm": true, "byModule": true,
}

var bugOrderBys = map[string]bool{
	"id_asc": true, "id_desc": true,
	"severity_asc": true, "severity_desc": true,
	"pri_asc": true, "pri_desc": true,
	"status_asc": true, "status_desc": true,
	"openedBy_asc": true, "openedDate_asc": true,
	"assignedTo_asc": true, "resolvedBy_asc": true,
	"resolution_asc": true, "title_asc": true, "os_asc": true,
}

var taskOrderBys = map[string]bool{
	"id_asc": true, "id_desc": true,
	"begin_asc": true, "begin_desc": true,
	"end_asc": true, "end_desc": true,
	"status_asc": true, "status_desc": true,
	"name_asc": true, "owner_asc": true,
	"product_asc": true, "project_asc": true, "build_asc": true,
}

var productStatuses = map[string]bool{"noclosed": true, "all": true, "closed": true}

func (s *Session) get(ctx context.Context, path string) (json.RawMessage, error) {
	var data json.RawMessage
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		data, fetchErr = s.Client.Get(inner, path)
		return fetchErr
	})
	return data, err
}

var productMenuPattern = regexp.MustCompile(`showSearchMenu\('product',\s*'(\d+)'`)

// DefaultProduct returns the product the web UI would open for this user. ZenTao
// keeps it in the lastProduct cookie and renders it into the QA workspace as
// showSearchMenu('product', '<id>', ...). Falls back to the first accessible
// product when the workspace is unavailable.
func (s *Session) DefaultProduct(ctx context.Context) (int, error) {
	var productID int
	err := s.Read(ctx, func(inner context.Context) error {
		body, fetchErr := s.Client.GetHTML(inner, "qa.html")
		if fetchErr != nil {
			return fetchErr
		}
		if match := productMenuPattern.FindSubmatch(body); len(match) == 2 {
			productID = asInt(string(match[1]))
		}
		return nil
	})
	if err == nil && productID > 0 {
		return productID, nil
	}
	products, productErr := s.Products(ctx, "noclosed", 1, 1, 0)
	if productErr != nil {
		return 0, productErr
	}
	if len(products.Items) == 0 {
		return 0, nil
	}
	return products.Items[0].ID, nil
}

// Me refreshes the signed-in user through my-profile, reusing Read so password
// mode can re-login exactly like every other read.
func (s *Session) Me(ctx context.Context) (User, error) {
	var user User
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		user, fetchErr = s.Client.Validate(inner)
		return fetchErr
	})
	return user, err
}

func (s *Session) Products(ctx context.Context, status string, page, pageSize, recTotal int) (ListResult[Product], error) {
	result := ListResult[Product]{Items: []Product{}}
	if status == "" {
		status = "noclosed"
	}
	if !productStatuses[status] {
		return result, fmt.Errorf("%w: status %q", ErrInvalidParam, status)
	}
	page, pageSize = clampPage(page, pageSize)
	if recTotal == 0 && page > 1 {
		first, err := s.productsOnce(ctx, status, 1, pageSize, 0)
		if err != nil {
			return result, err
		}
		recTotal = first.Total
	}
	return s.productsOnce(ctx, status, page, pageSize, recTotal)
}

func (s *Session) productsOnce(ctx context.Context, status string, page, pageSize, recTotal int) (ListResult[Product], error) {
	result := ListResult[Product]{Items: []Product{}}
	path, err := BuildPath("product", "all", "0", "0", status, "order_desc", Itoa(recTotal), Itoa(pageSize), Itoa(page))
	if err != nil {
		return result, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return result, err
	}
	var payload struct {
		Products     map[string]string `json:"products"`
		ProductStats []map[string]any  `json:"productStats"`
		Pager        Pager             `json:"pager"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return result, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	// productStats is the server-paginated, status-filtered slice; the products
	// map holds every product and ignores the filter.
	for _, stat := range payload.ProductStats {
		id := asInt(stat["id"])
		if id == 0 {
			continue
		}
		name := asString(stat["name"])
		if name == "" {
			name = payload.Products[Itoa(id)]
		}
		result.Items = append(result.Items, Product{
			ID:     id,
			Name:   htmlText(name),
			Code:   asString(stat["code"]),
			Status: asString(stat["status"]),
		})
	}
	if len(result.Items) == 0 {
		for key, name := range payload.Products {
			id := asInt(key)
			if id == 0 {
				continue
			}
			result.Items = append(result.Items, Product{ID: id, Name: htmlText(name)})
		}
		sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].ID < result.Items[j].ID })
	}
	return fillPage(result, payload.Pager, page, pageSize), nil
}

func (s *Session) Modules(ctx context.Context, productID int) ([]Module, error) {
	if productID <= 0 {
		return nil, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	path, err := BuildPath("bug", "browse", Itoa(productID), "0", "all", "0", "id_desc", "0", "1", "1")
	if err != nil {
		return nil, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Modules map[string]string `json:"modules"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	return BuildModules(payload.Modules), nil
}

func (s *Session) Bugs(ctx context.Context, query BugQuery) (ListResult[Bug], error) {
	result := ListResult[Bug]{Items: []Bug{}}
	if query.ProductID <= 0 {
		return result, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	browseType := query.BrowseType
	if browseType == "" {
		browseType = "unclosed"
	}
	if !bugBrowseTypes[browseType] {
		return result, fmt.Errorf("%w: browseType %q", ErrInvalidParam, browseType)
	}
	param := "0"
	if browseType == "byModule" || query.ModuleID > 0 {
		if query.ModuleID <= 0 {
			return result, fmt.Errorf("%w: moduleId", ErrInvalidParam)
		}
		browseType = "byModule"
		param = Itoa(query.ModuleID)
	}
	orderBy := query.OrderBy
	if orderBy == "" {
		orderBy = "id_desc"
	}
	if !bugOrderBys[orderBy] {
		return result, fmt.Errorf("%w: orderBy %q", ErrInvalidParam, orderBy)
	}
	page, pageSize := clampPage(query.Page, query.PageSize)
	recTotal := query.RecTotal
	if recTotal == 0 && page > 1 {
		first, err := s.bugsOnce(ctx, query.ProductID, browseType, param, orderBy, 1, pageSize, 0)
		if err != nil {
			return result, err
		}
		recTotal = first.Total
	}
	return s.bugsOnce(ctx, query.ProductID, browseType, param, orderBy, page, pageSize, recTotal)
}

func (s *Session) bugsOnce(ctx context.Context, productID int, browseType, param, orderBy string, page, pageSize, recTotal int) (ListResult[Bug], error) {
	result := ListResult[Bug]{Items: []Bug{}}
	path, err := BuildPath("bug", "browse", Itoa(productID), "0", browseType, param, orderBy, Itoa(recTotal), Itoa(pageSize), Itoa(page))
	if err != nil {
		return result, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return result, err
	}
	var payload struct {
		Bugs        json.RawMessage   `json:"bugs"`
		Pager       Pager             `json:"pager"`
		ProductName string            `json:"productName"`
		Users       map[string]string `json:"users"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return result, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	result.Items = TrimBugs(asMapList(payload.Bugs))
	result.Users = pickUsers(payload.Users, bugAccounts(result.Items)...)
	return fillPage(result, payload.Pager, page, pageSize), nil
}

func (s *Session) Bug(ctx context.Context, bugID int) (BugDetail, error) {
	detail := BugDetail{Users: map[string]string{}, Actions: []Action{}, ModulePath: []Module{}}
	if bugID <= 0 {
		return detail, fmt.Errorf("%w: bugId", ErrInvalidParam)
	}
	path, err := BuildPath("bug", "view", Itoa(bugID))
	if err != nil {
		return detail, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return detail, err
	}
	var payload struct {
		Bug         map[string]any            `json:"bug"`
		Users       map[string]string         `json:"users"`
		Actions     map[string]map[string]any `json:"actions"`
		ModulePath  []map[string]any          `json:"modulePath"`
		ProductName string                    `json:"productName"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return detail, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	if payload.Bug == nil {
		return detail, ErrNotFound
	}
	detail.Bug = TrimBug(payload.Bug)
	detail.Users = pickUsers(payload.Users, detail.Bug.AssignedTo, detail.Bug.OpenedBy, detail.Bug.ResolvedBy, detail.Bug.ClosedBy)
	detail.Actions = TrimActions(payload.Actions)
	detail.ProductName = payload.ProductName
	for _, node := range payload.ModulePath {
		detail.ModulePath = append(detail.ModulePath, Module{
			ID:     asInt(node["id"]),
			Name:   asString(node["name"]),
			Path:   asString(node["path"]),
			Parent: asInt(node["parent"]),
		})
	}
	return detail, nil
}

func (s *Session) TestTasks(ctx context.Context, query TaskQuery) (ListResult[TestTask], error) {
	result := ListResult[TestTask]{Items: []TestTask{}}
	if query.ProductID <= 0 {
		return result, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	scope := query.Scope
	if scope == "" {
		scope = "local"
	}
	if scope != "local" && scope != "all" {
		return result, fmt.Errorf("%w: scope %q", ErrInvalidParam, scope)
	}
	status := query.Status
	if status == "" {
		status = "totalStatus"
	}
	switch status {
	case "totalStatus", "wait", "doing", "blocked", "done":
	default:
		return result, fmt.Errorf("%w: status %q", ErrInvalidParam, status)
	}
	orderBy := query.OrderBy
	if orderBy == "" {
		orderBy = "id_desc"
	}
	if !taskOrderBys[orderBy] {
		return result, fmt.Errorf("%w: orderBy %q", ErrInvalidParam, orderBy)
	}
	page, pageSize := clampPage(query.Page, query.PageSize)
	recTotal := query.RecTotal
	if recTotal == 0 && page > 1 {
		first, err := s.tasksOnce(ctx, query.ProductID, scope+","+status, orderBy, 1, pageSize, 0)
		if err != nil {
			return result, err
		}
		recTotal = first.Total
	}
	return s.tasksOnce(ctx, query.ProductID, scope+","+status, orderBy, page, pageSize, recTotal)
}

func (s *Session) tasksOnce(ctx context.Context, productID int, kind, orderBy string, page, pageSize, recTotal int) (ListResult[TestTask], error) {
	result := ListResult[TestTask]{Items: []TestTask{}}
	path, err := BuildPath("testtask", "browse", Itoa(productID), "0", kind, orderBy, Itoa(recTotal), Itoa(pageSize), Itoa(page))
	if err != nil {
		return result, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return result, err
	}
	var payload struct {
		Tasks       json.RawMessage   `json:"tasks"`
		Users       map[string]string `json:"users"`
		Pager       Pager             `json:"pager"`
		ProductName string            `json:"productName"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return result, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	result.Items = TrimTaskList(asMapList(payload.Tasks))
	owners := make([]string, 0, len(result.Items))
	for _, task := range result.Items {
		owners = append(owners, task.Owner)
	}
	result.Users = pickUsers(payload.Users, owners...)
	return fillPage(result, payload.Pager, page, pageSize), nil
}

// MyTestTasks lists the test tasks this account owns — ZenTao's "我的地盘 →
// 我的版本". The view itself filters by owner, so no product id is involved.
// scope "open" is the unfinished bucket, "done" the finished one.
func (s *Session) MyTestTasks(ctx context.Context, scope string, page, pageSize, recTotal int) (ListResult[TestTask], error) {
	result := ListResult[TestTask]{Items: []TestTask{}}
	if scope == "" {
		scope = "open"
	}
	var view string
	switch scope {
	case "open":
		// ZenTao routes the `wait` bucket to "我负责的未完成".
		view = "wait"
	case "done":
		view = "done"
	default:
		return result, fmt.Errorf("%w: scope %q", ErrInvalidParam, scope)
	}
	page, pageSize = clampPage(page, pageSize)
	if recTotal == 0 && page > 1 {
		first, err := s.myTestTasksOnce(ctx, view, 1, pageSize, 0)
		if err != nil {
			return result, err
		}
		recTotal = first.Total
	}
	return s.myTestTasksOnce(ctx, view, page, pageSize, recTotal)
}

func (s *Session) myTestTasksOnce(ctx context.Context, view string, page, pageSize, recTotal int) (ListResult[TestTask], error) {
	result := ListResult[TestTask]{Items: []TestTask{}}
	path, err := BuildPath("my", "testtask", view, "id_desc", Itoa(recTotal), Itoa(pageSize), Itoa(page))
	if err != nil {
		return result, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return result, err
	}
	var payload struct {
		Tasks json.RawMessage   `json:"tasks"`
		Users map[string]string `json:"users"`
		Pager Pager             `json:"pager"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return result, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	result.Items = TrimTaskList(asMapList(payload.Tasks))
	owners := make([]string, 0, len(result.Items))
	for _, task := range result.Items {
		owners = append(owners, task.Owner)
	}
	result.Users = pickUsers(payload.Users, owners...)
	return fillPage(result, payload.Pager, page, pageSize), nil
}

func (s *Session) TestTask(ctx context.Context, taskID int) (TestTaskDetail, error) {
	detail := TestTaskDetail{Users: map[string]string{}, Stories: []StoryRef{}, Bugs: []Bug{}}
	if taskID <= 0 {
		return detail, fmt.Errorf("%w: taskId", ErrInvalidParam)
	}
	path, err := BuildPath("testtask", "view", Itoa(taskID))
	if err != nil {
		return detail, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return detail, err
	}
	var payload struct {
		Task    map[string]any    `json:"task"`
		Users   map[string]string `json:"users"`
		Stories json.RawMessage   `json:"stories"`
		Bugs    []map[string]any  `json:"bugs"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return detail, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	if payload.Task == nil {
		return detail, ErrNotFound
	}
	detail.Task = TrimTask(payload.Task)
	detail.Desc = asString(payload.Task["desc"])
	detail.MailTo = asString(payload.Task["mailto"])
	if payload.Users != nil {
		detail.Users = payload.Users
	}
	detail.Bugs = TrimBugs(payload.Bugs)
	for _, story := range asMapList(payload.Stories) {
		detail.Stories = append(detail.Stories, StoryRef{ID: asInt(story["id"]), Title: htmlText(asString(story["title"]))})
	}
	return detail, nil
}

func (s *Session) CaseRuns(ctx context.Context, query CaseQuery) (ListResult[CaseRun], error) {
	result := ListResult[CaseRun]{Items: []CaseRun{}}
	if query.TaskID <= 0 {
		return result, fmt.Errorf("%w: taskId", ErrInvalidParam)
	}
	browseType := query.BrowseType
	if browseType == "" {
		browseType = "all"
	}
	if browseType != "all" && browseType != "byModule" {
		return result, fmt.Errorf("%w: browseType %q", ErrInvalidParam, browseType)
	}
	orderBy := query.OrderBy
	if orderBy == "" {
		orderBy = "id_desc"
	}
	if !taskOrderBys[orderBy] {
		return result, fmt.Errorf("%w: orderBy %q", ErrInvalidParam, orderBy)
	}
	page, pageSize := clampPage(query.Page, query.PageSize)
	if query.RecTotal == 0 && page > 1 {
		first, err := s.casesOnce(ctx, query.TaskID, browseType, orderBy, 1, pageSize, 0)
		if err != nil {
			return result, err
		}
		query.RecTotal = first.Total
	}
	return s.casesOnce(ctx, query.TaskID, browseType, orderBy, page, pageSize, query.RecTotal)
}

func (s *Session) casesOnce(ctx context.Context, taskID int, browseType, orderBy string, page, pageSize, recTotal int) (ListResult[CaseRun], error) {
	result := ListResult[CaseRun]{Items: []CaseRun{}}
	path, err := BuildPath("testtask", "cases", Itoa(taskID), browseType, "0", orderBy, Itoa(recTotal), Itoa(pageSize), Itoa(page))
	if err != nil {
		return result, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return result, err
	}
	var payload struct {
		Runs  json.RawMessage   `json:"runs"`
		Users map[string]string `json:"users"`
		Pager Pager             `json:"pager"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return result, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	for _, run := range asMapList(payload.Runs) {
		result.Items = append(result.Items, TrimRun(run))
	}
	runAccounts := make([]string, 0, len(result.Items)*2)
	for _, run := range result.Items {
		runAccounts = append(runAccounts, run.AssignedTo, run.OpenedBy)
	}
	result.Users = pickUsers(payload.Users, runAccounts...)
	return fillPage(result, payload.Pager, page, pageSize), nil
}

// Users returns account -> realname for one product's users.
func (s *Session) Users(ctx context.Context, productID int) (map[string]string, error) {
	if productID <= 0 {
		products, err := s.Products(ctx, "noclosed", 1, 1, 0)
		if err != nil {
			return nil, err
		}
		if len(products.Items) == 0 {
			return map[string]string{}, nil
		}
		productID = products.Items[0].ID
	}
	path, err := BuildPath("bug", "browse", Itoa(productID), "0", "all", "0", "id_desc", "0", "1", "1")
	if err != nil {
		return nil, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Users map[string]string `json:"users"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	return payload.Users, nil
}

// pickUsers keeps only the accounts a payload actually references, so list
// responses stay small (the raw map holds ~190 accounts).
func pickUsers(all map[string]string, accounts ...string) map[string]string {
	if len(all) == 0 {
		return nil
	}
	picked := map[string]string{}
	for _, account := range accounts {
		if account == "" {
			continue
		}
		if name, ok := all[account]; ok {
			picked[account] = name
		}
	}
	return picked
}

func bugAccounts(bugs []Bug) []string {
	accounts := make([]string, 0, len(bugs)*4)
	for _, bug := range bugs {
		accounts = append(accounts, bug.AssignedTo, bug.OpenedBy, bug.ResolvedBy, bug.ClosedBy)
	}
	return accounts
}

func clampPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func fillPage[T any](result ListResult[T], pager Pager, page, pageSize int) ListResult[T] {
	result.Page = page
	result.PageSize = pageSize
	result.Total = pager.RecTotal
	result.PageTotal = pager.PageTotal
	return result
}

// SearchItem is one hit from ZenTao's full-text search.
type SearchItem struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

// Search runs ZenTao's full-text search (POST search-index.json). The instance
// returns 10 hits per page regardless of pageSize.
func (s *Session) Search(ctx context.Context, keyword, objectType string, page, recTotal int) (ListResult[SearchItem], error) {
	result := ListResult[SearchItem]{Items: []SearchItem{}}
	keyword = strings.TrimSpace(keyword)
	if keyword == "" || len(keyword) > 100 {
		return result, fmt.Errorf("%w: keyword", ErrInvalidParam)
	}
	if objectType == "" {
		objectType = "bug"
	}
	if objectType != "bug" && objectType != "all" {
		return result, fmt.Errorf("%w: type", ErrInvalidParam)
	}
	if page < 1 {
		page = 1
	}
	path := "search-index.json"
	if recTotal > 0 {
		path = fmt.Sprintf("search-index-%d-%d.json", recTotal, page)
	}
	form := url.Values{}
	form.Set("words", keyword)
	form.Set("type", objectType)
	var data json.RawMessage
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		data, fetchErr = s.Client.PostForm(inner, path, form)
		return fetchErr
	})
	if err != nil {
		return result, err
	}
	var payload struct {
		Results map[string]map[string]any `json:"results"`
		Pager   Pager                     `json:"pager"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return result, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	for key, item := range payload.Results {
		id := asInt(item["objectID"])
		if id == 0 {
			id = asInt(key)
		}
		if id == 0 {
			continue
		}
		result.Items = append(result.Items, SearchItem{
			ID:    id,
			Title: htmlText(stripTags(asString(item["title"]))),
			Type:  asString(item["objectType"]),
		})
	}
	sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].ID > result.Items[j].ID })
	pageSize := payload.Pager.RecPerPage
	if pageSize <= 0 {
		pageSize = 10
	}
	return fillPage(result, payload.Pager, page, pageSize), nil
}

// ExportBugsCSV renders the current filter to CSV (UTF-8 BOM for Excel).
func (s *Session) ExportBugsCSV(ctx context.Context, query BugQuery, limit int) (string, error) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 2000 {
		limit = 2000
	}
	query.Page = 1
	query.PageSize = 100
	query.RecTotal = 0
	bugs := make([]Bug, 0, limit)
	for page := 1; len(bugs) < limit; page++ {
		query.Page = page
		pageResult, err := s.Bugs(ctx, query)
		if err != nil {
			return "", err
		}
		bugs = append(bugs, pageResult.Items...)
		if len(pageResult.Items) == 0 || page >= pageResult.PageTotal || len(bugs) >= pageResult.Total {
			break
		}
	}
	if len(bugs) > limit {
		bugs = bugs[:limit]
	}
	var builder strings.Builder
	builder.WriteString("")
	builder.WriteString("ID,标题,级别,优先级,类型,状态,指派给,创建人,创建时间,解决人,解决方案\r\n")
	for _, bug := range bugs {
		fields := []string{
			Itoa(bug.ID), bug.Title, Itoa(bug.Severity), Itoa(bug.Pri), bug.Type, bug.Status,
			bug.AssignedTo, bug.OpenedBy, bug.OpenedDate, bug.ResolvedBy, bug.Resolution,
		}
		for index, field := range fields {
			if index > 0 {
				builder.WriteString(",")
			}
			builder.WriteString(csvField(field))
		}
		builder.WriteString("\r\n")
	}
	return builder.String(), nil
}

func csvField(value string) string {
	if strings.ContainsAny(value, ",\"\r\n") {
		return "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
	}
	return value
}

// StoryQuery is the filter for the product requirement list.
type StoryQuery struct {
	ProductID  int
	BrowseType string
	ModuleID   int
	OrderBy    string
	Page       int
	PageSize   int
	RecTotal   int
}

var storyBrowseTypes = map[string]bool{
	"unclosed": true, "unplan": true, "allstory": true, "assignedtome": true,
	"openedbyme": true, "reviewedbyme": true, "closedbyme": true, "draftstory": true,
	"activestory": true, "changedstory": true, "willclose": true, "closedstory": true,
	"byModule": true,
}

var storyOrderBys = map[string]bool{
	"id_asc": true, "id_desc": true, "pri_asc": true, "pri_desc": true,
	"title_asc": true, "title_desc": true, "plan_asc": true, "plan_desc": true,
	"openedBy_asc": true, "openedBy_desc": true, "assignedTo_asc": true,
	"estimate_asc": true, "estimate_desc": true, "status_asc": true,
	"status_desc": true, "stage_asc": true, "stage_desc": true,
}

// Stories lists product requirements through product-browse (story-browse is
// denied for ordinary accounts on this instance).
func (s *Session) Stories(ctx context.Context, query StoryQuery) (ListResult[Story], error) {
	result := ListResult[Story]{Items: []Story{}}
	if query.ProductID <= 0 {
		return result, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	browseType := query.BrowseType
	if browseType == "" {
		browseType = "unclosed"
	}
	if !storyBrowseTypes[browseType] {
		return result, fmt.Errorf("%w: browseType %q", ErrInvalidParam, browseType)
	}
	param := "0"
	if browseType == "byModule" || query.ModuleID > 0 {
		if query.ModuleID <= 0 {
			return result, fmt.Errorf("%w: moduleId", ErrInvalidParam)
		}
		browseType = "byModule"
		param = Itoa(query.ModuleID)
	}
	orderBy := query.OrderBy
	if orderBy == "" {
		orderBy = "id_desc"
	}
	if !storyOrderBys[orderBy] {
		return result, fmt.Errorf("%w: orderBy %q", ErrInvalidParam, orderBy)
	}
	page, pageSize := clampPage(query.Page, query.PageSize)
	recTotal := query.RecTotal
	if recTotal == 0 && page > 1 {
		first, err := s.storiesOnce(ctx, query.ProductID, browseType, param, orderBy, 1, pageSize, 0)
		if err != nil {
			return result, err
		}
		recTotal = first.Total
	}
	return s.storiesOnce(ctx, query.ProductID, browseType, param, orderBy, page, pageSize, recTotal)
}

func (s *Session) storiesOnce(ctx context.Context, productID int, browseType, param, orderBy string, page, pageSize, recTotal int) (ListResult[Story], error) {
	result := ListResult[Story]{Items: []Story{}}
	path, err := BuildPath("product", "browse", Itoa(productID), "0", browseType, param, orderBy, Itoa(recTotal), Itoa(pageSize), Itoa(page))
	if err != nil {
		return result, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return result, err
	}
	var payload struct {
		Stories json.RawMessage   `json:"stories"`
		Users   map[string]string `json:"users"`
		Pager   Pager             `json:"pager"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return result, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	result.Items = TrimStories(asMapList(payload.Stories))
	accounts := make([]string, 0, len(result.Items)*2)
	for _, story := range result.Items {
		accounts = append(accounts, story.OpenedBy, story.AssignedTo)
	}
	result.Users = pickUsers(payload.Users, accounts...)
	return fillPage(result, payload.Pager, page, pageSize), nil
}

// Story loads one requirement with its description and linked objects.
func (s *Session) Story(ctx context.Context, storyID int) (StoryDetail, error) {
	detail := StoryDetail{Users: map[string]string{}, Actions: []Action{}, ModulePath: []Module{}, Bugs: []Bug{}}
	if storyID <= 0 {
		return detail, fmt.Errorf("%w: storyId", ErrInvalidParam)
	}
	path, err := BuildPath("story", "view", Itoa(storyID))
	if err != nil {
		return detail, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return detail, err
	}
	var payload struct {
		Story      map[string]any            `json:"story"`
		Users      map[string]string         `json:"users"`
		Actions    map[string]map[string]any `json:"actions"`
		ModulePath []map[string]any          `json:"modulePath"`
		Bugs       []map[string]any          `json:"bugs"`
		Tasks      []map[string]any          `json:"tasks"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return detail, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	if payload.Story == nil {
		return detail, ErrNotFound
	}
	detail.Story = TrimStory(payload.Story)
	detail.Users = pickUsers(payload.Users, detail.Story.OpenedBy, detail.Story.AssignedTo)
	detail.Actions = TrimActions(payload.Actions)
	detail.Bugs = TrimBugs(payload.Bugs)
	detail.Tasks = payload.Tasks
	for _, node := range payload.ModulePath {
		detail.ModulePath = append(detail.ModulePath, Module{
			ID:     asInt(node["id"]),
			Name:   htmlText(asString(node["name"])),
			Path:   asString(node["path"]),
			Parent: asInt(node["parent"]),
		})
	}
	return detail, nil
}

// StoryModules returns the requirement module tree of one product. It is a
// different tree from the bug module tree.
func (s *Session) StoryModules(ctx context.Context, productID int) ([]Module, error) {
	if productID <= 0 {
		return nil, fmt.Errorf("%w: productId", ErrInvalidParam)
	}
	path, err := BuildPath("product", "browse", Itoa(productID), "0", "unclosed", "0", "id_desc", "0", "1", "1")
	if err != nil {
		return nil, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Modules map[string]string `json:"modules"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	return BuildModules(payload.Modules), nil
}

// Projects lists projects / iterations (project-all).
func (s *Session) Projects(ctx context.Context) ([]Project, error) {
	s.optionsMu.Lock()
	if len(s.projectsCache) > 0 {
		cached := s.projectsCache
		s.optionsMu.Unlock()
		return cached, nil
	}
	s.optionsMu.Unlock()

	data, err := s.get(ctx, "project-all.json")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Projects     map[string]string `json:"projects"`
		ProjectStats []map[string]any  `json:"projectStats"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	statuses := map[int]string{}
	for _, stat := range payload.ProjectStats {
		statuses[asInt(stat["id"])] = asString(stat["status"])
	}
	projects := make([]Project, 0, len(payload.Projects))
	for key, name := range payload.Projects {
		id := asInt(key)
		if id == 0 {
			continue
		}
		projects = append(projects, Project{ID: id, Name: htmlText(name), Status: statuses[id]})
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].ID > projects[j].ID })
	if len(projects) > 800 {
		projects = projects[:800]
	}
	s.optionsMu.Lock()
	s.projectsCache = projects
	s.optionsMu.Unlock()
	return projects, nil
}

// ProjectStoryQuery filters the iteration-scoped requirement list.
type ProjectStoryQuery struct {
	ProjectID  int
	ProductID  int
	ModuleID   int
	BrowseType string
	OrderBy    string
	Page       int
	PageSize   int
	RecTotal   int
}

var projectStoryOrderBys = map[string]bool{
	"id_asc": true, "id_desc": true, "order_asc": true, "order_desc": true,
	"pri_asc": true, "pri_desc": true, "title_asc": true, "title_desc": true,
	"openedBy_asc": true, "assignedTo_asc": true, "estimate_asc": true,
	"estimate_desc": true, "status_asc": true, "status_desc": true,
	"stage_asc": true, "stage_desc": true,
}

// ProjectStories lists requirements of one iteration (project-story).
func (s *Session) ProjectStories(ctx context.Context, query ProjectStoryQuery) (ListResult[Story], error) {
	result := ListResult[Story]{Items: []Story{}}
	if query.ProjectID <= 0 {
		return result, fmt.Errorf("%w: projectId", ErrInvalidParam)
	}
	orderBy := query.OrderBy
	if orderBy == "" {
		orderBy = "order_desc"
	}
	if !projectStoryOrderBys[orderBy] {
		return result, fmt.Errorf("%w: orderBy %q", ErrInvalidParam, orderBy)
	}
	browseType := query.BrowseType
	param := "0"
	switch {
	case query.ModuleID > 0:
		browseType, param = "byModule", Itoa(query.ModuleID)
	case query.ProductID > 0:
		browseType, param = "byProduct", Itoa(query.ProductID)
	case browseType == "":
		browseType = "byModule"
	}
	if browseType != "byModule" && browseType != "byProduct" {
		return result, fmt.Errorf("%w: browseType %q", ErrInvalidParam, browseType)
	}
	page, pageSize := clampPage(query.Page, query.PageSize)
	path, err := BuildPath("project", "story", Itoa(query.ProjectID), orderBy, browseType, param, Itoa(query.RecTotal), Itoa(pageSize), Itoa(page))
	if err != nil {
		return result, err
	}
	data, err := s.get(ctx, path)
	if err != nil {
		return result, err
	}
	var payload struct {
		Stories    json.RawMessage   `json:"stories"`
		Users      map[string]string `json:"users"`
		Pager      Pager             `json:"pager"`
		StoryTasks map[string]any    `json:"storyTasks"`
		StoryBugs  map[string]any    `json:"storyBugs"`
		StoryCases map[string]any    `json:"storyCases"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return result, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	for _, item := range asMapList(payload.Stories) {
		story := TrimStory(item)
		if story.ID == 0 {
			continue
		}
		key := Itoa(story.ID)
		story.ProjectID = asInt(item["project"])
		story.TaskCount = asInt(payload.StoryTasks[key])
		story.BugCount = asInt(payload.StoryBugs[key])
		story.CaseCount = asInt(payload.StoryCases[key])
		result.Items = append(result.Items, story)
	}
	sort.Slice(result.Items, func(i, j int) bool {
		if orderBy == "order_desc" || orderBy == "order_asc" {
			return result.Items[i].ID > result.Items[j].ID
		}
		return result.Items[i].ID > result.Items[j].ID
	})
	accounts := make([]string, 0, len(result.Items)*2)
	for _, story := range result.Items {
		accounts = append(accounts, story.OpenedBy, story.AssignedTo)
	}
	result.Users = pickUsers(payload.Users, accounts...)
	return fillPage(result, payload.Pager, page, pageSize), nil
}

// FetchFile 读取禅道里的图片/附件，供界面在内联加载失败时兜底。
func (s *Session) FetchFile(ctx context.Context, path string) (string, string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, "..") {
		return "", "", fmt.Errorf("%w: path", ErrInvalidParam)
	}
	var data []byte
	var contentType string
	err := s.Read(ctx, func(inner context.Context) error {
		var fetchErr error
		data, contentType, fetchErr = s.Client.GetBinary(inner, trimmed)
		return fetchErr
	})
	if err != nil {
		return "", "", err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return base64.StdEncoding.EncodeToString(data), contentType, nil
}
