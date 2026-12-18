package catalog

// SetLive replaces the models of provider pid with the list its server
// reported, for example a local Ollama server. The list replaces the
// catalog's own entries for pid; a model the catalog also knows keeps the
// catalog's details. An empty list removes the live entry, so the catalog
// entries (if any) show again.
func (c *Catalog) SetLive(pid, name string, models []Model) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(models) == 0 {
		delete(c.live, pid)
		return
	}
	if c.live == nil {
		c.live = map[string]SnapshotProvider{}
	}
	p := SnapshotProvider{Name: name, Models: make(map[string]Model, len(models))}
	for _, m := range models {
		if m.ID == "" {
			continue
		}
		m = m.clone()
		m.ProviderID = pid
		if m.Name == "" {
			m.Name = m.ID
		}
		p.Models[m.ID] = m
	}
	c.live[pid] = p
}

// view returns the current snapshot with the live lists applied.
func (c *Catalog) view() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.live) == 0 {
		return c.current
	}
	out := make(Snapshot, len(c.current)+len(c.live))
	for pid, p := range c.current {
		out[pid] = p
	}
	for pid, lp := range c.live {
		known := c.current[pid]
		p := SnapshotProvider{Name: lp.Name, Models: make(map[string]Model, len(lp.Models))}
		if p.Name == "" {
			p.Name = known.Name
		}
		for mid, m := range lp.Models {
			if km, ok := known.Models[mid]; ok {
				m = km
			}
			p.Models[mid] = m
		}
		out[pid] = p
	}
	return out
}
