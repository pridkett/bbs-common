package terminal

import "sync"

// ResizeSource supplies the latest dimensions and wakes the current screen.
// Only the session owner consumes Changes, including while a door is running.
type ResizeSource struct {
	Current func() Profile
	Changes <-chan struct{}
}

type ResizeState struct {
	mu      sync.Mutex
	profile Profile
	changed chan struct{}
}

func NewResizeState(profile Profile) *ResizeState {
	return &ResizeState{profile: profile, changed: make(chan struct{}, 1)}
}

func (r *ResizeState) Source() ResizeSource {
	return ResizeSource{Current: r.Current, Changes: r.changed}
}

func (r *ResizeState) Current() Profile {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.profile
}

func (r *ResizeState) Update(profile Profile) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.profile == profile {
		return
	}
	r.profile = profile
	select {
	case r.changed <- struct{}{}:
	default: // The consumer always reads the latest dimensions.
	}
}

func (c *Console) refreshProfile() bool {
	if c.Resize.Current == nil {
		return false
	}
	profile := c.Resize.Current()
	if profile == c.Profile {
		return false
	}
	c.Profile = profile
	return true
}
