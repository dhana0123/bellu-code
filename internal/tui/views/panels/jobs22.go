package panels

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The model of the Composer_Job_Tabs (Requirements 22.51 to 22.53). The row
// itself is drawn by views/composerui; this file holds the tab list, the
// default tab, the stepping and the items of each tab.

// JobTab is one tab of the Composer_Job_Tabs. The values follow the order in
// which the default tab is chosen (Requirement 22.52).
type JobTab int

const (
	JobSubagents JobTab = iota
	JobJobs
	JobShells
	JobTerminals
	jobTabCount
)

// JobTabCount is the number of tabs.
const JobTabCount = int(jobTabCount)

var jobTabNames = [jobTabCount]string{"Subagents", "Jobs", "Shells", "Terminals"}

// Name is the label of the tab.
func (t JobTab) Name() string {
	if t < 0 || t >= jobTabCount {
		return ""
	}
	return jobTabNames[t]
}

// jobDisplayOrder is the order of the tabs in the row (Requirement 22.51).
var jobDisplayOrder = [jobTabCount]JobTab{JobSubagents, JobShells, JobJobs, JobTerminals}

// JobCount is how many items a tab has and how many of them are busy.
type JobCount struct{ Items, Busy int }

// JobTabs returns the tabs that have items in display order, and the active
// tab: active when it is listed, else the first listed tab, else Subagents.
func JobTabs(counts [JobTabCount]JobCount, active JobTab) (tabs []JobTab, act JobTab) {
	for _, t := range jobDisplayOrder {
		if counts[t].Items > 0 {
			tabs = append(tabs, t)
		}
	}
	act = JobSubagents
	if len(tabs) > 0 {
		act = tabs[0]
	}
	for _, t := range tabs {
		if t == active {
			act = active
		}
	}
	return tabs, act
}

// DefaultJobTab is the first tab with busy items in the order Subagents, Jobs,
// Shells, Terminals, and Subagents when none is busy.
func DefaultJobTab(counts [JobTabCount]JobCount) JobTab {
	for _, t := range []JobTab{JobSubagents, JobJobs, JobShells, JobTerminals} {
		if counts[t].Busy > 0 && counts[t].Items > 0 {
			return t
		}
	}
	return JobSubagents
}

// StepJobTab moves dir (-1 or 1) tabs from active inside tabs, wrapping. An
// active tab that is not listed moves to the first (dir > 0) or last tab.
func StepJobTab(tabs []JobTab, active JobTab, dir int) JobTab {
	if len(tabs) == 0 {
		return JobSubagents
	}
	for i, t := range tabs {
		if t == active {
			return tabs[((i+dir)%len(tabs)+len(tabs))%len(tabs)]
		}
	}
	if dir < 0 {
		return tabs[len(tabs)-1]
	}
	return tabs[0]
}

// JobItem is one row of a tab.
type JobItem struct {
	// ID is the child session, the shell id, the part id or the terminal number.
	ID     string
	Title  string
	Detail string
	Busy   bool
	// Dialog is the Dialog that enter opens on a Jobs item (Requirement 22.39).
	Dialog *store.DialogState
}

// JobsView is the items of every tab.
type JobsView [JobTabCount][]JobItem

// Counts returns the item and busy counts of every tab.
func (j JobsView) Counts() (c [JobTabCount]JobCount) {
	for t := range j {
		c[t].Items = len(j[t])
		for _, it := range j[t] {
			if it.Busy {
				c[t].Busy++
			}
		}
	}
	return c
}

// JobShellRunning reports whether a shell command is still running.
func JobShellRunning(s api.ShellInfo) bool {
	return s.ExitCode == nil && (s.Status == "" || s.Status == "running")
}

// SubagentItems lists the background subagents. Each one the Core returns is
// running, so each is busy.
func SubagentItems(children []api.BackgroundChild) []JobItem {
	out := make([]JobItem, 0, len(children))
	for _, c := range children {
		agent := c.Agent
		if agent == "" {
			agent = "subagent"
		}
		out = append(out, JobItem{ID: c.SessionID, Title: agent, Detail: c.SessionID, Busy: true})
	}
	return out
}

// ShellItems lists the shell commands of the session.
func ShellItems(shells []api.ShellInfo, now time.Time) []JobItem {
	out := make([]JobItem, 0, len(shells))
	for _, s := range shells {
		d := s.Status
		if s.ExitCode != nil {
			d += " (exit " + strconv.Itoa(*s.ExitCode) + ")"
		}
		if a := age(now, s.Started); a != "" {
			d += " " + a
		}
		out = append(out, JobItem{ID: s.ID, Title: oneLine(s.Command), Detail: strings.TrimSpace(d), Busy: JobShellRunning(s)})
	}
	return out
}

// TerminalItems lists the Terminal_Tabs of a session by title. A tab is not
// busy: a shell that waits for input is idle.
func TerminalItems(session string) []JobItem {
	var out []JobItem
	for i, t := range TerminalTabTitles(session) {
		out = append(out, JobItem{ID: strconv.Itoa(i), Title: t})
	}
	return out
}

// TerminalTabTitles returns the titles of the Terminal_Tabs of the session,
// from the hub of the panel opened last for it.
func TerminalTabTitles(session string) []string {
	h := hubOf(session)
	if h == nil {
		return nil
	}
	s := h.sets[session]
	if s == nil {
		return nil
	}
	out := make([]string, len(s.tabs))
	for i, tb := range s.tabs {
		out[i] = tb.title()
	}
	return out
}

// SelectTerminalTab makes tab i (0-based) the shown one of the session, as the
// terminal list dialog does, and reports whether it exists.
func SelectTerminalTab(session string, i int) bool {
	h := hubOf(session)
	if h == nil {
		return false
	}
	s := h.sets[session]
	if s == nil || i < 0 || i >= len(s.tabs) {
		return false
	}
	s.active, s.picked = i, true
	return true
}

// CodemodeSource lists the running `codemode` tool parts of a session for the
// Jobs tab (Requirement 22.53). The timeline tool package imports the app
// package, which imports this one, so views/session installs it.
var CodemodeSource func(*store.SessionState) []JobItem

// codemodeItems returns the Jobs tab items of a session.
func codemodeItems(ss *store.SessionState) []JobItem {
	if CodemodeSource == nil {
		return nil
	}
	return CodemodeSource(ss)
}

// BuildJobs returns the items of every tab for a session.
func BuildJobs(st JobTabsState, ss *store.SessionState, session string, now time.Time) JobsView {
	var v JobsView
	v[JobSubagents] = SubagentItems(st.Data.Children)
	v[JobShells] = ShellItems(st.Data.Shells, now)
	v[JobJobs] = codemodeItems(ss)
	v[JobTerminals] = TerminalItems(session)
	return v
}

// Effects and messages of the Composer_Job_Tabs.
const (
	// EffJobsLoad reads GET /api/session/{id}/background and GET /api/shell.
	// Args: session_id, req.
	EffJobsLoad store.EffectKind = "panel.jobs.load"
	// EffJobInterrupt interrupts a child session with POST
	// /api/session/{id}/interrupt. Args: session_id (the parent), child_id.
	EffJobInterrupt store.EffectKind = "panel.jobs.interrupt"
)

// JobsLoaded is the answer of EffJobsLoad.
type JobsLoaded struct {
	Session string
	Req     int
	Data    api.JobsData
	Err     string
}

// JobInterrupted is the answer of EffJobInterrupt. Err is empty on success.
type JobInterrupted struct {
	Session string
	ChildID string
	Err     string
}

// JobTabsState is the Composer_Job_Tabs of one session.
type JobTabsState struct {
	Open    bool
	Active  JobTab
	Chosen  bool // the user stepped to a tab, so a reload keeps it
	Cursor  [JobTabCount]int
	Data    api.JobsData
	Loaded  bool
	Req     int
	Err     string
	Notice  string
	Pending map[string]bool // ids with a kill or interrupt in flight
}

var jobStates = struct {
	mu sync.Mutex
	m  map[string]*JobTabsState
}{m: map[string]*JobTabsState{}}

// JobTabsOf returns a copy of the state of a session.
func JobTabsOf(session string) JobTabsState {
	jobStates.mu.Lock()
	defer jobStates.mu.Unlock()
	if s := jobStates.m[session]; s != nil {
		c := *s
		c.Pending = map[string]bool{}
		for k, v := range s.Pending {
			c.Pending[k] = v
		}
		return c
	}
	return JobTabsState{}
}

// UpdateJobTabs changes the state of a session under the lock.
func UpdateJobTabs(session string, fn func(*JobTabsState)) {
	jobStates.mu.Lock()
	defer jobStates.mu.Unlock()
	s := jobStates.m[session]
	if s == nil {
		s = &JobTabsState{}
		jobStates.m[session] = s
	}
	fn(s)
}

// ResetJobTabs forgets every state (tests), including the terminal hubs the
// Terminals tab reads, so a panel opened by an earlier test lists no tab.
func ResetJobTabs() {
	jobStates.mu.Lock()
	jobStates.m = map[string]*JobTabsState{}
	jobStates.mu.Unlock()
	hubsMu.Lock()
	hubs = map[string]*TermHub{}
	hubsMu.Unlock()
}

// ToggleJobTabs opens or closes the row of a session and returns the load
// request to send when it opened.
func ToggleJobTabs(session string) (open bool, load store.Effect) {
	UpdateJobTabs(session, func(s *JobTabsState) {
		s.Open = !s.Open
		open = s.Open
		if open {
			s.Req++
			s.Chosen, s.Err, s.Notice = false, "", ""
			load = store.NewEffect(EffJobsLoad, "session_id", session, "req", strconv.Itoa(s.Req))
		}
	})
	return open, load
}

// ApplyJobsLoaded stores the answer of a load. The first load of an opening
// selects the default tab (Requirement 22.52).
func ApplyJobsLoaded(m JobsLoaded, ss *store.SessionState) {
	UpdateJobTabs(m.Session, func(s *JobTabsState) {
		if m.Req != s.Req {
			return
		}
		if m.Err != "" {
			s.Err = m.Err
			s.Loaded = true
			return
		}
		s.Err = ""
		s.Data = m.Data
		first := !s.Loaded
		s.Loaded = true
		if first || !s.Chosen {
			var v JobsView
			v[JobSubagents] = SubagentItems(m.Data.Children)
			v[JobShells] = ShellItems(m.Data.Shells, time.Now())
			v[JobJobs] = codemodeItems(ss)
			v[JobTerminals] = TerminalItems(m.Session)
			s.Active = DefaultJobTab(v.Counts())
		}
	})
}

// JobOp is what a key on the row asks the root to do.
type JobOp int

const (
	JobOpNone      JobOp = iota
	JobOpClose           // esc
	JobOpOpen            // enter on an item
	JobOpInterrupt       // ctrl+d on a subagent
	JobOpKill            // ctrl+d on a running shell
)

// JobKeyResult is the answer of HandleJobKey.
type JobKeyResult struct {
	Consumed bool
	Op       JobOp
	Tab      JobTab
	Item     JobItem
}

// HandleJobKey handles a key while the row is open. Left and right step the
// tabs with wrapping, up and down move the selection, enter opens, ctrl+d
// interrupts a subagent or kills a shell and esc closes (Requirements 22.52,
// 22.53). Any other key is not consumed, so typing reaches the Composer.
func HandleJobKey(session string, v JobsView, k dialogs.Key) JobKeyResult {
	var res JobKeyResult
	UpdateJobTabs(session, func(s *JobTabsState) {
		if !s.Open {
			return
		}
		if k.Is("esc") {
			s.Open = false
			res = JobKeyResult{Consumed: true, Op: JobOpClose}
			return
		}
		tabs, act := JobTabs(v.Counts(), s.Active)
		s.Active = act
		if len(tabs) == 0 {
			return
		}
		items := v[act]
		cur := min(max(s.Cursor[act], 0), max(len(items)-1, 0))
		res.Tab = act
		switch {
		case k.Is("left"), k.Is("right"):
			dir := 1
			if k.Is("left") {
				dir = -1
			}
			s.Active, s.Chosen = StepJobTab(tabs, act, dir), true
			res.Consumed = true
		case k.Is("up"):
			s.Cursor[act] = max(cur-1, 0)
			res.Consumed = true
		case k.Is("down"):
			s.Cursor[act] = min(cur+1, max(len(items)-1, 0))
			res.Consumed = true
		case k.Is("enter"):
			res.Consumed = true
			if len(items) > 0 {
				res.Op, res.Item = JobOpOpen, items[cur]
			}
		case k.Is("ctrl+d"):
			res.Consumed = true
			if len(items) == 0 {
				return
			}
			res.Item = items[cur]
			switch {
			case act == JobSubagents && !s.Pending[res.Item.ID]:
				res.Op = JobOpInterrupt
			case act == JobShells && res.Item.Busy && !s.Pending[res.Item.ID]:
				res.Op = JobOpKill
			}
			if res.Op != JobOpNone {
				if s.Pending == nil {
					s.Pending = map[string]bool{}
				}
				s.Pending[res.Item.ID] = true
			}
		}
	})
	return res
}
