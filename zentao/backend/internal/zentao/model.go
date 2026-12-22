package zentao

// User is the signed-in account. ZenTao also returns a password hash on
// my-profile; the struct deliberately has no field for it.
type User struct {
	ID       string `json:"id"`
	Account  string `json:"account"`
	RealName string `json:"realname"`
}

// Product is normalised from ZenTao's {id: name} map plus productStats.
type Product struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Code   string `json:"code"`
	Status string `json:"status"`
}

// Module is a Bug module tree node.
type Module struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Parent int    `json:"parent"`
}

// Bug is the whitelisted subset the workbench needs.
type Bug struct {
	ID            int    `json:"id"`
	ProductID     int    `json:"productId"`
	Branch        int    `json:"branch"`
	ModuleID      int    `json:"moduleId"`
	ProjectID     int    `json:"projectId"`
	Title         string `json:"title"`
	Severity      int    `json:"severity"`
	Pri           int    `json:"pri"`
	Type          string `json:"type"`
	Status        string `json:"status"`
	AssignedTo    string `json:"assignedTo"`
	OpenedBy      string `json:"openedBy"`
	OpenedDate    string `json:"openedDate"`
	ResolvedBy    string `json:"resolvedBy"`
	Resolution    string `json:"resolution"`
	ResolvedDate  string `json:"resolvedDate"`
	ClosedBy      string `json:"closedBy"`
	ClosedDate    string `json:"closedDate"`
	OpenedBuild   string `json:"openedBuild"`
	Keywords      string `json:"keywords"`
	Steps         string `json:"steps,omitempty"`
	OS            string `json:"os,omitempty"`
	Browser       string `json:"browser,omitempty"`
	Hardware      string `json:"hardware,omitempty"`
	Found         string `json:"found,omitempty"`
	DuplicateBug  int    `json:"duplicateBug"`
	Confirmed     bool   `json:"confirmed"`
	Plan          int    `json:"plan,omitempty"`
	Story         int    `json:"story,omitempty"`
	Task          int    `json:"task,omitempty"`
	Deadline      string `json:"deadline,omitempty"`
	Color         string `json:"color,omitempty"`
	ResolvedBuild string `json:"resolvedBuild,omitempty"`
}

// Action is one history entry from bug-view / testtask-view.
type Action struct {
	ID      int    `json:"id"`
	Actor   string `json:"actor"`
	Action  string `json:"action"`
	Date    string `json:"date"`
	Comment string `json:"comment"`
}

// TestTask is a ZenTao test task.
type TestTask struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	ProductID   int    `json:"productId"`
	ProjectID   int    `json:"projectId"`
	BuildID     int    `json:"buildId"`
	Owner       string `json:"owner"`
	Pri         int    `json:"pri"`
	Begin       string `json:"begin"`
	End         string `json:"end"`
	Status      string `json:"status"`
	ProductName string `json:"productName,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	BuildName   string `json:"buildName,omitempty"`
}

// CaseRun is one row of a test task's case list.
type CaseRun struct {
	ID         int    `json:"id"`
	CaseID     int    `json:"caseId"`
	Title      string `json:"title"`
	AssignedTo string `json:"assignedTo"`
	Status     string `json:"status"`
	Result     string `json:"result"`
	Real       string `json:"real"`
	OpenedBy   string `json:"openedBy"`
	OpenedDate string `json:"openedDate"`
}

// ListResult is the shared pagination envelope returned by every list RPC.
type ListResult[T any] struct {
	Items     []T               `json:"items"`
	Page      int               `json:"page"`
	PageSize  int               `json:"pageSize"`
	Total     int               `json:"total"`
	PageTotal int               `json:"pageTotal"`
	Users     map[string]string `json:"users,omitempty"`
}

// Story is a ZenTao product requirement.
type Story struct {
	ID           int     `json:"id"`
	ProductID    int     `json:"productId"`
	ModuleID     int     `json:"moduleId"`
	PlanID       int     `json:"planId"`
	Title        string  `json:"title"`
	Keywords     string  `json:"keywords,omitempty"`
	Type         string  `json:"type,omitempty"`
	Pri          int     `json:"pri"`
	Estimate     float64 `json:"estimate"`
	Status       string  `json:"status"`
	Stage        string  `json:"stage"`
	OpenedBy     string  `json:"openedBy"`
	OpenedDate   string  `json:"openedDate"`
	AssignedTo   string  `json:"assignedTo"`
	ClosedReason string  `json:"closedReason,omitempty"`
	Version      int     `json:"version"`
	PlanTitle    string  `json:"planTitle,omitempty"`
	Spec         string  `json:"spec,omitempty"`
	Verify       string  `json:"verify,omitempty"`
	ProjectID    int     `json:"projectId,omitempty"`
	TaskCount    int     `json:"taskCount,omitempty"`
	BugCount     int     `json:"bugCount,omitempty"`
	CaseCount    int     `json:"caseCount,omitempty"`
}

// Project is a ZenTao project / iteration.
type Project struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status,omitempty"`
}

// StoryDetail adds the linked objects shown in the workbench drawer.
type StoryDetail struct {
	Story      Story             `json:"story"`
	Users      map[string]string `json:"users"`
	Actions    []Action          `json:"actions"`
	ModulePath []Module          `json:"modulePath"`
	Bugs       []Bug             `json:"bugs"`
	Tasks      []map[string]any  `json:"tasks,omitempty"`
}
