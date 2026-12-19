package app

// IsMember reports whether this server is a node of a cluster, running
// its master's configuration.
func (a *App) IsMember() bool {
	a.am.mu.Lock()
	defer a.am.mu.Unlock()
	return a.am.member != nil
}
