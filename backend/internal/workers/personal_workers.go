package workers

import (
	"context"
	"log"
	"sync"
	"time"
)

// Personal fork (docs/PERSONAL.md): the periodic jobs of the fork's own
// features, all on one small runner.

// PeriodicJob is one job of the PeriodicWorker
type PeriodicJob struct {
	Name     string
	Interval time.Duration
	// Delay is how long after the start the first run happens
	Delay time.Duration
	Run   func(ctx context.Context) error
}

// PeriodicWorker runs a job on an interval until it is stopped. A run that
// panics is logged and does not stop the next one.
type PeriodicWorker struct {
	job    PeriodicJob
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewPeriodicWorker(job PeriodicJob) *PeriodicWorker {
	ctx, cancel := context.WithCancel(context.Background())
	return &PeriodicWorker{job: job, ctx: ctx, cancel: cancel}
}

// Start begins the periodic runs
func (w *PeriodicWorker) Start() {
	log.Printf("Starting %s worker (interval: %s)", w.job.Name, w.job.Interval)
	w.wg.Add(1)
	go w.run()
}

// Stop ends the worker and waits for a running pass (safe to call more than once)
func (w *PeriodicWorker) Stop() {
	w.cancel()
	w.wg.Wait()
}

func (w *PeriodicWorker) run() {
	defer w.wg.Done()
	select {
	case <-time.After(w.job.Delay):
	case <-w.ctx.Done():
		return
	}
	w.once()

	ticker := time.NewTicker(w.job.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			w.once()
		case <-w.ctx.Done():
			return
		}
	}
}

func (w *PeriodicWorker) once() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("%s worker crashed: %v", w.job.Name, r)
		}
	}()
	if err := w.job.Run(w.ctx); err != nil && w.ctx.Err() == nil {
		log.Printf("%s worker: %v", w.job.Name, err)
	}
}
