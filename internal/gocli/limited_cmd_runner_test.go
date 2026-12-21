package gocli_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type blockingRunner struct {
	inFlight    atomic.Int32
	maxInFlight atomic.Int32
	release     chan struct{}
}

func (r *blockingRunner) RunGoCommand(...string) (string, error) {
	n := r.inFlight.Add(1)
	for {
		m := r.maxInFlight.Load()
		if n <= m || r.maxInFlight.CompareAndSwap(m, n) {
			break
		}
	}
	<-r.release
	r.inFlight.Add(-1)
	return "", nil
}

func (r *blockingRunner) RunGoCommandStdout(args ...string) (string, error) {
	return r.RunGoCommand(args...)
}

func (r *blockingRunner) WithDir(string) gocli.GoCmdRunner { return r }

func (r *blockingRunner) WithEnv(...string) gocli.GoCmdRunner { return r }

func (r *blockingRunner) WithTimeout(time.Duration) gocli.GoCmdRunner { return r }

func TestLimitedCmdRunnerBoundsConcurrency(t *testing.T) {
	inner := &blockingRunner{release: make(chan struct{})}
	limited := gocli.NewLimitedCmdRunner(inner, 3)
	inDir := limited.WithDir("/elsewhere")                           // must share the same slots
	withEnv := limited.WithEnv("GOPROXY=off").WithTimeout(time.Hour) // and so must this one

	var wg sync.WaitGroup
	for i := range 10 {
		runner := gocli.GoCmdRunner(limited)
		switch i % 4 {
		case 0:
			runner = inDir
		case 1:
			runner = withEnv
		}
		run := runner.RunGoCommand
		if i%3 == 0 {
			run = runner.RunGoCommandStdout // must take a slot too
		}
		wg.Go(func() {
			_, err := run("version")
			assert.NoError(t, err)
		})
	}

	require.Eventually(t, func() bool { return inner.inFlight.Load() == 3 }, time.Second, time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, int32(3), inner.maxInFlight.Load())
	close(inner.release)
	wg.Wait()
	assert.Equal(t, int32(3), inner.maxInFlight.Load())
}

func TestNewLimitedCmdRunnerPanicsOnInvalidLimit(t *testing.T) {
	assert.Panics(t, func() { gocli.NewLimitedCmdRunner(&blockingRunner{}, 0) })
}
