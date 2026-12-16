package belluscan

import "sort"

// In-memory scan progress held by ScanRootStore (Req 6.5, 6.6, 6.7, 9.3, 9.4).
// Nothing here is persisted: after a Bellud restart percent and events are
// gone and Root.Percent is nil.

// MaxScanEvents is the ring buffer capacity per scan (Req 6.5, 6.6).
const MaxScanEvents = 500

// subBuffer is the per-subscriber channel capacity.
const subBuffer = 256

// ProgressItem is one new item delivered to a subscriber. Exactly one field
// is set. Done carries the final root status (StatusSucceeded/StatusFailed);
// the channel is closed right after it.
type ProgressItem struct {
	Percent *int
	Event   *ScanEvent
	Done    *string
}

// ScanProgress is the run-scoped state of one scan.
type ScanProgress struct {
	ScanID  string
	Percent int
	// HasPercent is false until the first progress line arrives.
	HasPercent bool
	Engines    map[string]EngineStatus
	// CurrentEngine and CurrentFile track the latest engine_start / file event.
	CurrentEngine string
	CurrentFile   string
	Ended         bool
	FinalStatus   string
	Error         string

	ring    [MaxScanEvents]ScanEvent
	start   int // index of the oldest event
	n       int // events held
	nextSeq uint64
	subs    map[int]chan ProgressItem
	nextSub int
}

// ProgressSnapshot is a point-in-time copy of a scan's progress.
type ProgressSnapshot struct {
	ScanID        string
	Percent       int
	HasPercent    bool
	Events        []ScanEvent // ascending Seq, only Seq > the requested cursor
	Engines       []EngineStatus
	CurrentEngine string
	CurrentFile   string
	Ended         bool
	FinalStatus   string
	Error         string
}

func (s *ScanRootStore) withPercent(r Root) Root {
	// caller holds s.mu
	if p, ok := s.prog[r.ScanID]; ok && r.ScanID != "" && p.HasPercent {
		v := p.Percent
		r.Percent = &v
	}
	return r
}

func (s *ScanRootStore) progLocked(scanID string) *ScanProgress {
	p, ok := s.prog[scanID]
	if !ok {
		p = &ScanProgress{ScanID: scanID, Engines: map[string]EngineStatus{}, subs: map[int]chan ProgressItem{}}
		s.prog[scanID] = p
	}
	return p
}

// BeginScan creates empty progress for scanID so it resolves before the first
// line arrives. It is a no-op when the scan already has progress.
func (s *ScanRootStore) BeginScan(scanID string) {
	s.mu.Lock()
	s.progLocked(scanID)
	s.mu.Unlock()
}

// HasScan reports whether progress exists for scanID.
func (s *ScanRootStore) HasScan(scanID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.prog[scanID]
	return ok
}

// publish fans item out without blocking. A subscriber whose buffer is full is
// closed and removed (documented policy: it must resubscribe with its last Seq
// as the cursor); the scan is never blocked. Caller holds s.mu for writing.
func (p *ScanProgress) publish(it ProgressItem) {
	for id, ch := range p.subs {
		select {
		case ch <- it:
		default:
			close(ch)
			delete(p.subs, id)
		}
	}
}

// ApplyProgress folds one parsed progress line into the state of scanID.
// Percent never decreases. Events get Seq from a counter that is never reset.
// It is a no-op after MarkScanEnded.
func (s *ScanRootStore) ApplyProgress(scanID string, pl ProgressLine) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.progLocked(scanID)
	if p.Ended {
		return
	}
	if pl.Percent != nil {
		v := *pl.Percent
		if v > 100 {
			v = 100
		}
		if v < 0 {
			v = 0
		}
		if !p.HasPercent || v > p.Percent {
			p.Percent, p.HasPercent = v, true
			pv := v
			p.publish(ProgressItem{Percent: &pv})
		}
	}
	ev, ok := pl.ScanEvent()
	if !ok {
		return
	}
	switch ev.Kind {
	case EventEngineStart:
		p.CurrentEngine = ev.Engine
	case EventEngineEnd:
		p.Engines[ev.Engine] = EngineStatus{Name: ev.Engine, Status: ev.Status, Reason: ev.Message}
		ev.Reason = ev.Message
		if p.CurrentEngine == ev.Engine {
			p.CurrentEngine = ""
		}
	case EventFile:
		p.CurrentFile = ev.File
	}
	p.nextSeq++
	ev.Seq = p.nextSeq
	if p.n < MaxScanEvents {
		p.ring[(p.start+p.n)%MaxScanEvents] = ev
		p.n++
	} else {
		p.ring[p.start] = ev
		p.start = (p.start + 1) % MaxScanEvents
	}
	cp := ev
	p.publish(ProgressItem{Event: &cp})
}

func (p *ScanProgress) snapshot(after uint64) ProgressSnapshot {
	snap := ProgressSnapshot{
		ScanID: p.ScanID, Percent: p.Percent, HasPercent: p.HasPercent,
		CurrentEngine: p.CurrentEngine, CurrentFile: p.CurrentFile,
		Ended: p.Ended, FinalStatus: p.FinalStatus, Error: p.Error,
	}
	for i := 0; i < p.n; i++ {
		if e := p.ring[(p.start+i)%MaxScanEvents]; e.Seq > after {
			snap.Events = append(snap.Events, e)
		}
	}
	for _, e := range p.Engines {
		snap.Engines = append(snap.Engines, e)
	}
	sort.Slice(snap.Engines, func(i, j int) bool { return snap.Engines[i].Name < snap.Engines[j].Name })
	return snap
}

// Snapshot returns the progress of scanID with events whose Seq is greater
// than after (0 for all retained events).
func (s *ScanRootStore) Snapshot(scanID string, after uint64) (ProgressSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.prog[scanID]
	if !ok {
		return ProgressSnapshot{}, false
	}
	return p.snapshot(after), true
}

// MarkScanEnded records the final status and error summary. Events stay
// available (Req 9.3). Subscribers receive a Done item and are closed.
func (s *ScanRootStore) MarkScanEnded(scanID, status, errSummary string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.progLocked(scanID)
	if p.Ended {
		return
	}
	p.Ended, p.FinalStatus, p.Error = true, status, errSummary
	p.CurrentEngine, p.CurrentFile = "", ""
	st := status
	p.publish(ProgressItem{Done: &st})
	p.closeSubs()
}

func (p *ScanProgress) closeSubs() {
	for id, ch := range p.subs {
		close(ch)
		delete(p.subs, id)
	}
}

// DeleteScan drops all progress of scanID, to be called when the scan record
// is deleted (Req 9.4). Subscribers are closed.
func (s *ScanRootStore) DeleteScan(scanID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.prog[scanID]; ok {
		p.closeSubs()
		delete(s.prog, scanID)
	}
}

// SubscribeScan atomically returns the snapshot (events after the cursor) and
// a channel of items that follow it. The channel is closed after a Done item,
// on DeleteScan, on cancel, or when the subscriber falls behind by more than
// the buffer size (then it should resubscribe with its last Seq). For an
// already ended scan the channel is returned closed. ok is false for an
// unknown scan.
func (s *ScanRootStore) SubscribeScan(scanID string, after uint64) (snap ProgressSnapshot, ch <-chan ProgressItem, cancel func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, found := s.prog[scanID]
	if !found {
		return ProgressSnapshot{}, nil, func() {}, false
	}
	snap = p.snapshot(after)
	c := make(chan ProgressItem, subBuffer)
	if p.Ended {
		close(c)
		return snap, c, func() {}, true
	}
	id := p.nextSub
	p.nextSub++
	p.subs[id] = c
	cancel = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if cur, ok := p.subs[id]; ok {
			close(cur)
			delete(p.subs, id)
		}
	}
	return snap, c, cancel, true
}

// SubscribeProgress is SubscribeScan without a snapshot.
func (s *ScanRootStore) SubscribeProgress(scanID string) (<-chan ProgressItem, func(), bool) {
	_, ch, cancel, ok := s.SubscribeScan(scanID, 0)
	return ch, cancel, ok
}
