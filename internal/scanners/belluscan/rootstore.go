package belluscan

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/store/sqlite"
)

// Root sources.
const (
	SourceAPI  = "api"  // added by the project-open call
	SourceEnv  = "env"  // BELLU_SCAN_ROOTS or the repository default
	SourceUser = "user" // added by hand
)

// Root run statuses (Req 34.1).
const (
	StatusNever     = "never"
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
)

// ErrEnvRoot means a root from the environment cannot be removed at runtime.
var ErrEnvRoot = errors.New("belluscan: root comes from the environment and cannot be removed")

// ErrUnknownRoot means the path is not a Scan_Root.
var ErrUnknownRoot = errors.New("belluscan: unknown root")

const tsFmt = "2006-01-02T15:04:05.000000000Z"

// Root is one Scan_Root with the state of its latest project scan.
type Root struct {
	Path    string
	Source  string
	AddedAt time.Time
	// AutoScan says whether automatic triggers may scan this root (Req 4.1).
	// Manual triggers ignore it.
	AutoScan  bool
	Status    string
	ScanID    string
	StartedAt *time.Time
	EndedAt   *time.Time
	// LastTriggeredAt is when the latest accepted trigger was recorded (queued,
	// whether the scan later ran or failed). Nil when never triggered.
	LastTriggeredAt *time.Time
	Error           string
	// Digest is the content digest of the last SUCCEEDED scan.
	Digest string
	// Report is the JSON summary of the latest scan (see RunSummary).
	Report json.RawMessage
	// Percent is the in-memory progress of the latest scan (Req 6.7). Nil when
	// no progress was reported for it (never run, or Bellud restarted). Never persisted.
	Percent *int
}

// RunSummary is what the Scanners page shows about the latest scan of a root
// (Req 34.5, 34.7). It is stored as Root.Report.
type RunSummary struct {
	ToolVersion     string         `json:"tool_version,omitempty"`
	RulePackVersion string         `json:"rule_pack_version,omitempty"`
	DataSource      string         `json:"data_source,omitempty"`
	UnresolvedPurls uint64         `json:"unresolved_purls,omitempty"`
	Engines         []EngineStatus `json:"engines,omitempty"`
	// Mode is the scan mode (full, incremental, diff, staged). Partial is true
	// when the counts cover only part of the project (diff, staged, baseline).
	Mode     string         `json:"mode,omitempty"`
	Partial  bool           `json:"partial,omitempty"`
	Baseline bool           `json:"baseline,omitempty"`
	Severity map[string]int `json:"severity,omitempty"`
	Warnings []string       `json:"warnings,omitempty"`
	Extra    map[string]any `json:"extra,omitempty"`
}

// Summarize builds the RunSummary of a report.
func Summarize(rep *Report) RunSummary {
	s := RunSummary{
		ToolVersion: rep.Tool.Version, RulePackVersion: rep.Tool.RulePackVersion,
		Engines: rep.Engines, Severity: map[string]int{},
	}
	s.Mode, s.Partial = rep.Mode(), rep.Partial()
	s.Warnings = rep.warningLines()
	for _, f := range rep.Findings {
		s.Severity[f.Severity]++
	}
	for _, e := range rep.Engines {
		if e.Name == EngineVuln {
			s.DataSource, s.UnresolvedPurls = e.DataSource, e.UnresolvedPurls
		}
	}
	return s
}

// EventKind says what changed.
type EventKind string

const (
	EventAdded   EventKind = "added"
	EventRemoved EventKind = "removed"
	EventUpdated EventKind = "updated"
)

// Event is sent to subscribers after a change is stored.
type Event struct {
	Kind EventKind
	Root Root
}

// ScanRootStore is a mutex-guarded cache over the scan_root table. Roots are
// the union of the persisted rows and the environment roots given to Open
// (which are persisted too, with source env). Remove deletes the row only and
// never touches findings (Req 34.8).
type ScanRootStore struct {
	db  *sqlite.Store
	now func() time.Time

	mu    sync.RWMutex
	roots map[string]Root
	subs  map[int]func(Event)
	next  int
	// prog is the in-memory, never-persisted progress of scans by scan ID.
	// The latest scan of a root is Root.ScanID.
	prog map[string]*ScanProgress
}

// OpenScanRootStore loads the roots and registers envRoots. Relative env paths
// are made absolute. A stored env root that envRoots no longer lists becomes a
// user root, so it can be removed; one that is too broad to scan (TooBroad)
// also has its Auto_Scan_Toggle switched off.
func OpenScanRootStore(ctx context.Context, db *sqlite.Store, envRoots []string) (*ScanRootStore, error) {
	s := &ScanRootStore{db: db, now: time.Now, roots: map[string]Root{}, subs: map[int]func(Event){}, prog: map[string]*ScanProgress{}}
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	for _, r := range envRoots {
		p, err := cleanRoot(r)
		if err != nil {
			return nil, err
		}
		if existing, ok := s.roots[p]; ok {
			if existing.Source == SourceEnv {
				continue
			}
			// An env root wins over a hand-added one: it cannot be removed.
			if err := s.setSource(ctx, p, SourceEnv); err != nil {
				return nil, err
			}
			continue
		}
		if _, err := s.add(ctx, p, SourceEnv); err != nil {
			return nil, err
		}
	}
	listed := map[string]bool{}
	for _, r := range envRoots {
		if p, err := cleanRoot(r); err == nil {
			listed[p] = true
		}
	}
	for p, r := range s.roots {
		if r.Source != SourceEnv || listed[p] {
			continue
		}
		if err := s.setSource(ctx, p, SourceUser); err != nil {
			return nil, err
		}
		if TooBroad(p) && r.AutoScan {
			if err := s.SetAutoScan(ctx, p, false); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

func parseTime(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t, err := time.Parse(tsFmt, s.String)
	if err != nil {
		return nil
	}
	return &t
}

func (s *ScanRootStore) load(ctx context.Context) error {
	rows, err := s.db.DB().QueryContext(ctx, `SELECT path, source, added_at, last_status, last_scan_id, last_started_at,
		last_ended_at, last_error, last_digest, last_report, auto_scan, last_triggered_at FROM scan_root WHERE workspace_id=?`, s.db.WorkspaceID())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r Root
		var added string
		var scanID, started, ended, lerr, digest, trig sql.NullString
		var report string
		var auto int
		if err := rows.Scan(&r.Path, &r.Source, &added, &r.Status, &scanID, &started, &ended, &lerr, &digest, &report, &auto, &trig); err != nil {
			return err
		}
		if t, err := time.Parse(tsFmt, added); err == nil {
			r.AddedAt = t
		}
		r.ScanID, r.Error, r.Digest = scanID.String, lerr.String, digest.String
		r.StartedAt, r.EndedAt = parseTime(started), parseTime(ended)
		r.LastTriggeredAt = parseTime(trig)
		r.Report = json.RawMessage(report)
		r.AutoScan = auto != 0
		s.roots[r.Path] = r
	}
	return rows.Err()
}

func (s *ScanRootStore) setSource(ctx context.Context, path, source string) error {
	err := s.db.Write(ctx, s.db.WorkspaceID(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE scan_root SET source=? WHERE workspace_id=? AND path=?`, source, s.db.WorkspaceID(), path)
		return err
	})
	if err != nil {
		return err
	}
	r := s.roots[path]
	r.Source = source
	s.roots[path] = r
	return nil
}

// SetAutoScan stores the Auto_Scan_Toggle of path and notifies subscribers.
// An unknown path is an error.
func (s *ScanRootStore) SetAutoScan(ctx context.Context, path string, on bool) error {
	p, err := cleanRoot(path)
	if err != nil {
		return err
	}
	s.mu.RLock()
	_, ok := s.roots[p]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w %q", ErrUnknownRoot, path)
	}
	v := 0
	if on {
		v = 1
	}
	err = s.db.Write(ctx, s.db.WorkspaceID(), func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE scan_root SET auto_scan=? WHERE workspace_id=? AND path=?`, v, s.db.WorkspaceID(), p)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w %q (removed)", ErrUnknownRoot, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	r, still := s.roots[p]
	if still {
		r.AutoScan = on
		s.roots[p] = r
	}
	s.mu.Unlock()
	if still {
		s.notify(Event{Kind: EventUpdated, Root: r})
	}
	return nil
}

// Subscribe registers fn for changes and returns a cancel function. fn runs
// synchronously on the goroutine that made the change, outside the store lock.
func (s *ScanRootStore) Subscribe(fn func(Event)) (cancel func()) {
	s.mu.Lock()
	id := s.next
	s.next++
	s.subs[id] = fn
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.subs, id)
		s.mu.Unlock()
	}
}

func (s *ScanRootStore) notify(e Event) {
	s.mu.RLock()
	fns := make([]func(Event), 0, len(s.subs))
	for _, f := range s.subs {
		fns = append(fns, f)
	}
	s.mu.RUnlock()
	for _, f := range fns {
		f(e)
	}
}

// Roots returns the sorted absolute paths of all roots.
func (s *ScanRootStore) Roots() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.roots))
	for p := range s.roots {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// List returns all roots sorted by path.
func (s *ScanRootStore) List() []Root {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Root, 0, len(s.roots))
	for _, r := range s.roots {
		out = append(out, s.withPercent(r))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// Get returns the root for path.
func (s *ScanRootStore) Get(path string) (Root, bool) {
	p, err := cleanRoot(path)
	if err != nil {
		return Root{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.roots[p]
	return s.withPercent(r), ok
}

// Add registers path (made absolute and cleaned). It reports whether the root
// is new; an existing root is left as it is.
func (s *ScanRootStore) Add(ctx context.Context, path, source string) (Root, bool, error) {
	p, err := cleanRoot(path)
	if err != nil {
		return Root{}, false, err
	}
	if source == "" {
		source = SourceAPI
	}
	s.mu.RLock()
	r, exists := s.roots[p]
	s.mu.RUnlock()
	if exists {
		return r, false, nil
	}
	r, err = s.add(ctx, p, source)
	if err != nil {
		return Root{}, false, err
	}
	s.notify(Event{Kind: EventAdded, Root: r})
	return r, true, nil
}

func (s *ScanRootStore) add(ctx context.Context, p, source string) (Root, error) {
	now := s.now().UTC()
	err := s.db.Write(ctx, s.db.WorkspaceID(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO scan_root(workspace_id, path, source, added_at, auto_scan) VALUES(?,?,?,?,1)`,
			s.db.WorkspaceID(), p, source, now.Format(tsFmt))
		return err
	})
	if err != nil {
		return Root{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.roots[p]; ok {
		return r, nil
	}
	r := Root{Path: p, Source: source, AddedAt: now, AutoScan: true, Status: StatusNever, Report: json.RawMessage("{}")}
	s.roots[p] = r
	return r, nil
}

// Remove deletes the root. Findings stay. It reports whether a root was removed.
func (s *ScanRootStore) Remove(ctx context.Context, path string) (bool, error) {
	p, err := cleanRoot(path)
	if err != nil {
		return false, err
	}
	s.mu.RLock()
	r, ok := s.roots[p]
	s.mu.RUnlock()
	if !ok {
		return false, nil
	}
	if r.Source == SourceEnv {
		return false, ErrEnvRoot
	}
	err = s.db.Write(ctx, s.db.WorkspaceID(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM scan_root WHERE workspace_id=? AND path=?`, s.db.WorkspaceID(), p)
		return err
	})
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	delete(s.roots, p)
	s.mu.Unlock()
	s.notify(Event{Kind: EventRemoved, Root: r})
	return true, nil
}

// RunUpdate is a change to the latest-scan columns of a root.
type RunUpdate struct {
	Status    string
	ScanID    string
	StartedAt *time.Time
	EndedAt   *time.Time
	// TriggeredAt, when set, records the Last_Triggered_Time; nil keeps it.
	TriggeredAt *time.Time
	Error       string
	// Digest is stored only with StatusSucceeded; other statuses keep the
	// digest of the last success.
	Digest  string
	Summary *RunSummary
}

// SetRun records the state of the latest scan of path. The root must exist
// (a root removed while its scan ran is not recreated).
func (s *ScanRootStore) SetRun(ctx context.Context, path string, u RunUpdate) error {
	p, err := cleanRoot(path)
	if err != nil {
		return err
	}
	switch u.Status {
	case StatusQueued, StatusRunning, StatusSucceeded, StatusFailed:
	default:
		return fmt.Errorf("belluscan: invalid root status %q", u.Status)
	}
	s.mu.RLock()
	cur, ok := s.roots[p]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w %q", ErrUnknownRoot, path)
	}
	next := cur
	next.Status, next.ScanID, next.StartedAt, next.EndedAt = u.Status, u.ScanID, u.StartedAt, u.EndedAt
	next.Error = u.Error
	if u.TriggeredAt != nil {
		t := *u.TriggeredAt
		next.LastTriggeredAt = &t
	}
	if u.Status == StatusSucceeded {
		next.Digest = u.Digest
	}
	if u.Summary != nil {
		raw, err := json.Marshal(u.Summary)
		if err != nil {
			return err
		}
		next.Report = raw
	}
	fmtT := func(t *time.Time) any {
		if t == nil {
			return nil
		}
		return t.UTC().Format(tsFmt)
	}
	err = s.db.Write(ctx, s.db.WorkspaceID(), func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE scan_root SET last_status=?, last_scan_id=NULLIF(?,''), last_started_at=?,
			last_ended_at=?, last_error=NULLIF(?,''), last_digest=NULLIF(?,''), last_report=?,
			last_triggered_at=? WHERE workspace_id=? AND path=?`,
			next.Status, next.ScanID, fmtT(next.StartedAt), fmtT(next.EndedAt), next.Error, next.Digest, string(next.Report),
			fmtT(next.LastTriggeredAt), s.db.WorkspaceID(), p)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w %q (removed)", ErrUnknownRoot, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	if _, still := s.roots[p]; still {
		s.roots[p] = next
	}
	s.mu.Unlock()
	s.notify(Event{Kind: EventUpdated, Root: next})
	return nil
}
