package zentao

import (
	"bytes"
	"encoding/json"
	"html"
	"sort"
	"strconv"
	"strings"
)

// htmlText decodes entities for plain-text fields (names, titles). HTML bodies
// such as steps/desc are left untouched and sanitised in the UI.
func htmlText(value string) string { return html.UnescapeString(value) }

// Pager mirrors ZenTao's pager block.
type Pager struct {
	RecTotal   int `json:"recTotal"`
	RecPerPage int `json:"recPerPage"`
	PageTotal  int `json:"pageTotal"`
	PageID     int `json:"pageID"`
}

// UnmarshalJSON accepts both numeric and string pager fields: product-all
// returns strings while bug-browse returns numbers on the same instance.
func (p *Pager) UnmarshalJSON(data []byte) error {
	var values map[string]any
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	p.RecTotal = asInt(values["recTotal"])
	p.RecPerPage = asInt(values["recPerPage"])
	p.PageTotal = asInt(values["pageTotal"])
	p.PageID = asInt(values["pageID"])
	return nil
}

// ParsePager decodes a pager object, tolerating string numbers.
func ParsePager(raw json.RawMessage) Pager {
	var pager Pager
	_ = json.Unmarshal(raw, &pager)
	return pager
}

func asString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		if typed {
			return "1"
		}
		return "0"
	default:
		return ""
	}
}

func asInt(value any) int {
	switch typed := value.(type) {
	case json.Number:
		parsed, _ := typed.Int64()
		return int(parsed)
	case float64:
		return int(typed)
	case string:
		parsed, _ := strconv.Atoi(strings.TrimSpace(typed))
		return parsed
	case bool:
		if typed {
			return 1
		}
		return 0
	default:
		return 0
	}
}

// TrimBug copies the detail whitelist out of a raw ZenTao bug object.
func TrimBug(raw map[string]any) Bug {
	return Bug{
		ID:            asInt(raw["id"]),
		ProductID:     asInt(raw["product"]),
		Branch:        asInt(raw["branch"]),
		ModuleID:      asInt(raw["module"]),
		ProjectID:     asInt(raw["project"]),
		Title:         htmlText(asString(raw["title"])),
		Severity:      asInt(raw["severity"]),
		Pri:           asInt(raw["pri"]),
		Type:          asString(raw["type"]),
		Status:        asString(raw["status"]),
		AssignedTo:    asString(raw["assignedTo"]),
		OpenedBy:      asString(raw["openedBy"]),
		OpenedDate:    asString(raw["openedDate"]),
		ResolvedBy:    asString(raw["resolvedBy"]),
		Resolution:    asString(raw["resolution"]),
		ResolvedDate:  asString(raw["resolvedDate"]),
		ClosedBy:      asString(raw["closedBy"]),
		ClosedDate:    asString(raw["closedDate"]),
		OpenedBuild:   asString(raw["openedBuild"]),
		Keywords:      htmlText(asString(raw["keywords"])),
		Steps:         asString(raw["steps"]),
		OS:            htmlText(asString(raw["os"])),
		Browser:       htmlText(asString(raw["browser"])),
		Hardware:      htmlText(asString(raw["hardware"])),
		Found:         htmlText(asString(raw["found"])),
		DuplicateBug:  asInt(raw["duplicateBug"]),
		Confirmed:     asString(raw["confirmed"]) != "0" && asString(raw["confirmed"]) != "",
		Plan:          asInt(raw["plan"]),
		Story:         asInt(raw["story"]),
		Task:          asInt(raw["task"]),
		Deadline:      asString(raw["deadline"]),
		Color:         asString(raw["color"]),
		ResolvedBuild: asString(raw["resolvedBuild"]),
	}
}

// TrimBugList drops detail-only fields so list responses stay small.
func TrimBugList(raw map[string]any) Bug {
	bug := TrimBug(raw)
	bug.Steps = ""
	bug.OS = ""
	bug.Browser = ""
	bug.Hardware = ""
	bug.Found = ""
	bug.DuplicateBug = 0
	return bug
}

// TrimBugs keeps the caller's order and drops entries without an id.
func TrimBugs(raw []map[string]any) []Bug {
	bugs := make([]Bug, 0, len(raw))
	for _, item := range raw {
		bug := TrimBugList(item)
		if bug.ID == 0 {
			continue
		}
		bugs = append(bugs, bug)
	}
	return bugs
}

// TrimTask copies only whitelisted test-task fields.
func TrimTask(raw map[string]any) TestTask {
	return TestTask{
		ID:          asInt(raw["id"]),
		Name:        htmlText(asString(raw["name"])),
		ProductID:   asInt(raw["product"]),
		ProjectID:   asInt(raw["project"]),
		BuildID:     asInt(raw["build"]),
		Owner:       asString(raw["owner"]),
		Pri:         asInt(raw["pri"]),
		Begin:       asString(raw["begin"]),
		End:         asString(raw["end"]),
		Status:      asString(raw["status"]),
		ProductName: htmlText(asString(raw["productName"])),
		ProjectName: htmlText(asString(raw["projectName"])),
		BuildName:   htmlText(asString(raw["buildName"])),
	}
}

// asMapList accepts either a JSON array of objects or a JSON object keyed by
// id and returns a list. ZenTao switches shape per product (testtask-browse
// returns an array for some products and a map for others).
func asMapList(raw json.RawMessage) []map[string]any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	switch trimmed[0] {
	case '[':
		var list []map[string]any
		if json.Unmarshal(trimmed, &list) == nil {
			return list
		}
	case '{':
		var mapped map[string]map[string]any
		if json.Unmarshal(trimmed, &mapped) == nil {
			out := make([]map[string]any, 0, len(mapped))
			for key, item := range mapped {
				if item == nil {
					continue
				}
				if _, ok := item["id"]; !ok {
					item["id"] = key
				}
				out = append(out, item)
			}
			return out
		}
	}
	return nil
}

// TrimTaskList normalises an already-flattened task list.
func TrimTaskList(raw []map[string]any) []TestTask {
	tasks := make([]TestTask, 0, len(raw))
	for _, item := range raw {
		task := TrimTask(item)
		if task.ID == 0 {
			continue
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID > tasks[j].ID })
	return tasks
}

// TrimTasks normalises a {id: task} map into a list, newest id first.
func TrimTasks(raw map[string]map[string]any) []TestTask {
	items := make([]map[string]any, 0, len(raw))
	for key, item := range raw {
		if item == nil {
			continue
		}
		if _, ok := item["id"]; !ok {
			item["id"] = key
		}
		items = append(items, item)
	}
	return TrimTaskList(items)
}

// TrimRun copies one test-task case row.
func TrimRun(raw map[string]any) CaseRun {
	return CaseRun{
		ID:         asInt(raw["id"]),
		CaseID:     asInt(raw["case"]),
		Title:      htmlText(firstNonEmpty(asString(raw["title"]), asString(raw["name"]))),
		AssignedTo: asString(raw["assignedTo"]),
		Status:     asString(raw["status"]),
		Result:     asString(raw["result"]),
		Real:       asString(raw["real"]),
		OpenedBy:   asString(raw["openedBy"]),
		OpenedDate: asString(raw["openedDate"]),
	}
}

// TrimActions normalises the {id: action} history map into a list.
func TrimActions(raw map[string]map[string]any) []Action {
	actions := make([]Action, 0, len(raw))
	for key, item := range raw {
		action := Action{
			ID:      asInt(item["id"]),
			Actor:   asString(item["actor"]),
			Action:  asString(item["action"]),
			Date:    asString(item["date"]),
			Comment: asString(item["comment"]),
		}
		if action.ID == 0 {
			action.ID = asInt(key)
		}
		actions = append(actions, action)
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i].ID < actions[j].ID })
	return actions
}

// BuildModules turns ZenTao's {id: "/a/b/c"} map into a flat list with parents.
func BuildModules(raw map[string]string) []Module {
	pathToID := make(map[string]int, len(raw))
	for key, path := range raw {
		if id := asInt(key); id != 0 {
			pathToID[path] = id
		}
	}
	modules := make([]Module, 0, len(raw))
	for key, path := range raw {
		id := asInt(key)
		if id == 0 || path == "" {
			continue
		}
		name := htmlText(path[strings.LastIndex(path, "/")+1:])
		parent := 0
		if cut := strings.LastIndex(path, "/"); cut > 0 {
			if parentID, ok := pathToID[path[:cut]]; ok {
				parent = parentID
			}
		}
		modules = append(modules, Module{ID: id, Name: name, Path: path, Parent: parent})
	}
	sort.Slice(modules, func(i, j int) bool { return modules[i].ID < modules[j].ID })
	return modules
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func asFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case json.Number:
		parsed, _ := typed.Float64()
		return parsed
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed
	default:
		return 0
	}
}

// TrimStory copies the whitelisted story fields.
func TrimStory(raw map[string]any) Story {
	return Story{
		ID:           asInt(raw["id"]),
		ProductID:    asInt(raw["product"]),
		ModuleID:     asInt(raw["module"]),
		PlanID:       asInt(raw["plan"]),
		Title:        htmlText(asString(raw["title"])),
		Keywords:     htmlText(asString(raw["keywords"])),
		Type:         asString(raw["type"]),
		Pri:          asInt(raw["pri"]),
		Estimate:     asFloat(raw["estimate"]),
		Status:       asString(raw["status"]),
		Stage:        asString(raw["stage"]),
		OpenedBy:     asString(raw["openedBy"]),
		OpenedDate:   asString(raw["openedDate"]),
		AssignedTo:   asString(raw["assignedTo"]),
		ClosedReason: asString(raw["closedReason"]),
		Version:      asInt(raw["version"]),
		PlanTitle:    htmlText(asString(raw["planTitle"])),
		Spec:         asString(raw["spec"]),
		Verify:       asString(raw["verify"]),
	}
}

func TrimStories(raw []map[string]any) []Story {
	stories := make([]Story, 0, len(raw))
	for _, item := range raw {
		story := TrimStory(item)
		if story.ID == 0 {
			continue
		}
		stories = append(stories, story)
	}
	return stories
}
