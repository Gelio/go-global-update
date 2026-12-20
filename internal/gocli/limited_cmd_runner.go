package gocli

import (
	"fmt"
	"time"
)

// LimitedCmdRunner runs at most a fixed number of go commands at the same time.
// Runners derived with WithDir share the same limit.
type LimitedCmdRunner struct {
	inner GoCmdRunner
	slots chan struct{}
}

// NewLimitedCmdRunner wraps inner so that at most limit commands run at once.
// It panics if limit is lower than 1.
func NewLimitedCmdRunner(inner GoCmdRunner, limit int) *LimitedCmdRunner {
	if limit < 1 {
		panic(fmt.Sprintf("limit must be at least 1, got %d", limit))
	}

	return &LimitedCmdRunner{inner: inner, slots: make(chan struct{}, limit)}
}

func (r *LimitedCmdRunner) RunGoCommand(args ...string) (string, error) {
	r.slots <- struct{}{}
	defer func() { <-r.slots }()

	return r.inner.RunGoCommand(args...)
}

func (r *LimitedCmdRunner) RunGoCommandStdout(args ...string) (string, error) {
	r.slots <- struct{}{}
	defer func() { <-r.slots }()

	return r.inner.RunGoCommandStdout(args...)
}

// WithDir returns a runner for dir that shares this runner's slots.
func (r *LimitedCmdRunner) WithDir(dir string) GoCmdRunner {
	return &LimitedCmdRunner{inner: r.inner.WithDir(dir), slots: r.slots}
}

// WithEnv returns a runner with env that shares this runner's slots.
func (r *LimitedCmdRunner) WithEnv(env ...string) GoCmdRunner {
	return &LimitedCmdRunner{inner: r.inner.WithEnv(env...), slots: r.slots}
}

// WithTimeout returns a runner with the timeout that shares this runner's
// slots. The timeout starts once a command has a slot.
func (r *LimitedCmdRunner) WithTimeout(timeout time.Duration) GoCmdRunner {
	return &LimitedCmdRunner{inner: r.inner.WithTimeout(timeout), slots: r.slots}
}
