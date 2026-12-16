package main

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// SimOutcome is the result of a queued simulation task.
type SimOutcome struct {
	Result any // *proto.RaidSimResult or *proto.StatWeightsResult
	Err    error
}

type simQueueJob struct {
	ctx        context.Context
	run        func(progress func(*proto.ProgressMetrics)) (any, error)
	onProgress func(*proto.ProgressMetrics)
	out        chan SimOutcome
}

// SimQueue runs simulation tasks on a fixed pool of worker goroutines. The
// pending queue is unbounded so Submit never blocks while workers are busy.
type SimQueue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	queue  []*simQueueJob
	closed bool
	wg     sync.WaitGroup
}

// NewSimQueue creates a SimQueue with the given number of workers.
// A non-positive worker count is treated as 1.
func NewSimQueue(workers int) *SimQueue {
	if workers <= 0 {
		workers = 1
	}
	q := &SimQueue{}
	q.cond = sync.NewCond(&q.mu)
	q.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go q.worker()
	}
	return q
}

func (q *SimQueue) worker() {
	defer q.wg.Done()
	for {
		q.mu.Lock()
		for len(q.queue) == 0 && !q.closed {
			q.cond.Wait()
		}
		if len(q.queue) == 0 && q.closed {
			q.mu.Unlock()
			return
		}
		job := q.queue[0]
		q.queue[0] = nil
		q.queue = q.queue[1:]
		q.mu.Unlock()

		q.execute(job)
	}
}

func (q *SimQueue) execute(job *simQueueJob) {
	out := simQueueRun(job)
	job.out <- out
}

func simQueueRun(job *simQueueJob) (out SimOutcome) {
	defer func() {
		if r := recover(); r != nil {
			out = SimOutcome{Err: fmt.Errorf("simulation task panicked: %v", r)}
		}
	}()

	if err := job.ctx.Err(); err != nil {
		return SimOutcome{Err: err}
	}

	progress := func(p *proto.ProgressMetrics) {
		if job.onProgress != nil {
			job.onProgress(p)
		}
	}
	result, err := job.run(progress)
	return SimOutcome{Result: result, Err: err}
}

// Submit enqueues a simulation task. It returns a buffered channel that
// receives exactly one SimOutcome. If ctx is canceled before the task starts,
// the outcome carries ctx.Err().
func (q *SimQueue) Submit(ctx context.Context, run func(progress func(*proto.ProgressMetrics)) (any, error), onProgress func(*proto.ProgressMetrics)) <-chan SimOutcome {
	if ctx == nil {
		ctx = context.Background()
	}
	out := make(chan SimOutcome, 1)
	job := &simQueueJob{
		ctx:        ctx,
		run:        run,
		onProgress: onProgress,
		out:        out,
	}

	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		out <- SimOutcome{Err: errors.New("simulation queue is closed")}
		return out
	}
	q.queue = append(q.queue, job)
	q.cond.Signal()
	q.mu.Unlock()
	return out
}

// Close stops accepting new tasks, waits for all queued and running tasks to
// finish, and shuts down the worker goroutines.
func (q *SimQueue) Close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
	q.wg.Wait()
}

// RunQuickSimRequest runs a raid sim asynchronously via core.RunRaidSimAsync,
// forwarding progress metrics to onProgress when it is non-nil.
func RunQuickSimRequest(ctx context.Context, req *proto.RaidSimRequest, onProgress func(*proto.ProgressMetrics)) (*proto.RaidSimResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reporter := make(chan *proto.ProgressMetrics, 10)
	go core.RunRaidSimAsync(req, reporter)

	for {
		select {
		case <-ctx.Done():
			// Keep draining so the core goroutine can finish and close the
			// reporter instead of blocking forever on a send.
			go func() {
				for range reporter {
				}
			}()
			return nil, ctx.Err()
		case metrics, ok := <-reporter:
			if !ok {
				return nil, errors.New("sim ended without result")
			}
			if onProgress != nil {
				onProgress(metrics)
			}
			if metrics.FinalRaidResult != nil {
				return metrics.FinalRaidResult, nil
			}
		}
	}
}

// RunStatWeightsRequest runs a stat weights sim asynchronously via
// core.StatWeightsAsync, forwarding progress metrics to onProgress when it is
// non-nil.
func RunStatWeightsRequest(ctx context.Context, req *proto.StatWeightsRequest, onProgress func(*proto.ProgressMetrics)) (*proto.StatWeightsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reporter := make(chan *proto.ProgressMetrics, 10)
	go core.StatWeightsAsync(req, reporter)

	for {
		select {
		case <-ctx.Done():
			// Keep draining so the core goroutine can finish and close the
			// reporter instead of blocking forever on a send.
			go func() {
				for range reporter {
				}
			}()
			return nil, ctx.Err()
		case metrics, ok := <-reporter:
			if !ok {
				return nil, errors.New("sim ended without result")
			}
			if onProgress != nil {
				onProgress(metrics)
			}
			if metrics.FinalWeightResult != nil {
				return metrics.FinalWeightResult, nil
			}
		}
	}
}
