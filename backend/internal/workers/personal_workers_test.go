package workers

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPeriodicWorker(t *testing.T) {
	var runs atomic.Int32
	worker := NewPeriodicWorker(PeriodicJob{
		Name:     "test",
		Interval: 5 * time.Millisecond,
		Run: func(context.Context) error {
			switch runs.Add(1) {
			case 1:
				return errors.New("a failed run is logged")
			case 2:
				panic("and so is a crash")
			}
			return nil
		},
	})
	worker.Start()
	// It goes on after the error and the panic
	require.Eventually(t, func() bool { return runs.Load() >= 4 }, 2*time.Second, time.Millisecond)
	worker.Stop()
	worker.Stop()

	stopped := runs.Load()
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, stopped, runs.Load(), "no runs after Stop")
}

func TestPeriodicWorker_StopsDuringTheDelay(t *testing.T) {
	var runs atomic.Int32
	worker := NewPeriodicWorker(PeriodicJob{
		Name: "test", Interval: time.Hour, Delay: time.Hour,
		Run: func(context.Context) error { runs.Add(1); return nil },
	})
	worker.Start()
	worker.Stop()
	assert.Zero(t, runs.Load())
}
