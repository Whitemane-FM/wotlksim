package main

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func simQueueWaitOutcome(t *testing.T, ch <-chan SimOutcome) SimOutcome {
	t.Helper()
	select {
	case out := <-ch:
		return out
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for sim outcome")
		return SimOutcome{}
	}
}

func TestSimQueueRespectsWorkerLimit(t *testing.T) {
	q := NewSimQueue(2)
	defer q.Close()

	var active int32
	var maxActive int32
	started := make(chan struct{}, 3)
	release := make(chan struct{})

	run := func(progress func(*proto.ProgressMetrics)) (any, error) {
		cur := atomic.AddInt32(&active, 1)
		for {
			prev := atomic.LoadInt32(&maxActive)
			if cur <= prev || atomic.CompareAndSwapInt32(&maxActive, prev, cur) {
				break
			}
		}
		started <- struct{}{}
		<-release
		atomic.AddInt32(&active, -1)
		return "ok", nil
	}

	outs := make([]<-chan SimOutcome, 3)
	for i := range outs {
		outs[i] = q.Submit(context.Background(), run, nil)
	}

	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for workers to start")
		}
	}
	close(release)

	for i, out := range outs {
		res := simQueueWaitOutcome(t, out)
		if res.Err != nil {
			t.Errorf("task %d error = %v, want nil", i, res.Err)
		}
		if res.Result != "ok" {
			t.Errorf("task %d result = %v, want \"ok\"", i, res.Result)
		}
	}

	if got := atomic.LoadInt32(&active); got != 0 {
		t.Errorf("active after completion = %d, want 0", got)
	}
	if got := atomic.LoadInt32(&maxActive); got != 2 {
		t.Errorf("max concurrent tasks = %d, want 2", got)
	}
}

func TestSimQueueFIFOAndResult(t *testing.T) {
	q := NewSimQueue(1)
	defer q.Close()

	var mu sync.Mutex
	var order []int
	outs := make([]<-chan SimOutcome, 3)
	for i := 0; i < 3; i++ {
		i := i
		outs[i] = q.Submit(context.Background(), func(progress func(*proto.ProgressMetrics)) (any, error) {
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			return i * 10, nil
		}, nil)
	}

	for i, out := range outs {
		res := simQueueWaitOutcome(t, out)
		if res.Err != nil {
			t.Errorf("task %d error = %v, want nil", i, res.Err)
		}
		if got, ok := res.Result.(int); !ok || got != i*10 {
			t.Errorf("task %d result = %v, want %d", i, res.Result, i*10)
		}
	}

	if !reflect.DeepEqual(order, []int{0, 1, 2}) {
		t.Errorf("execution order = %v, want [0 1 2]", order)
	}
}

func TestSimQueueRecoversPanic(t *testing.T) {
	q := NewSimQueue(1)
	defer q.Close()

	panicOut := q.Submit(context.Background(), func(progress func(*proto.ProgressMetrics)) (any, error) {
		panic("boom")
	}, nil)
	res := simQueueWaitOutcome(t, panicOut)
	if res.Err == nil {
		t.Fatal("panicking task returned nil error")
	}
	if !strings.Contains(res.Err.Error(), "boom") {
		t.Errorf("panic error = %q, want it to contain %q", res.Err.Error(), "boom")
	}

	nextOut := q.Submit(context.Background(), func(progress func(*proto.ProgressMetrics)) (any, error) {
		return 42, nil
	}, nil)
	next := simQueueWaitOutcome(t, nextOut)
	if next.Err != nil {
		t.Fatalf("task after panic error = %v, want nil", next.Err)
	}
	if next.Result != 42 {
		t.Errorf("task after panic result = %v, want 42", next.Result)
	}
}

func TestSimQueueCanceledContext(t *testing.T) {
	q := NewSimQueue(1)
	defer q.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var executed int32
	out := q.Submit(ctx, func(progress func(*proto.ProgressMetrics)) (any, error) {
		atomic.AddInt32(&executed, 1)
		return "should not run", nil
	}, nil)
	res := simQueueWaitOutcome(t, out)
	if res.Err != context.Canceled {
		t.Errorf("error = %v, want context.Canceled", res.Err)
	}
	if atomic.LoadInt32(&executed) != 0 {
		t.Error("run function was executed despite canceled context")
	}
}

func TestRunQuickSimRequest(t *testing.T) {
	if !core.WITH_DB {
		t.Skip("requires with_db build tag")
	}

	def, profile := simRequestBuildWarriorProfile(t)
	profile.Settings.Iterations = 5

	req, err := BuildQuickSimRequest(def, profile, nil, 1)
	if err != nil {
		t.Fatalf("BuildQuickSimRequest: %v", err)
	}

	var progressCalls int32
	result, err := RunQuickSimRequest(context.Background(), req, func(p *proto.ProgressMetrics) {
		atomic.AddInt32(&progressCalls, 1)
	})
	if err != nil {
		t.Fatalf("RunQuickSimRequest: %v", err)
	}
	if result == nil {
		t.Fatal("RunQuickSimRequest returned nil result")
	}
	if result.ErrorResult != "" {
		t.Fatalf("sim error: %s\nlogs: %s", result.ErrorResult, result.Logs)
	}
	if result.RaidMetrics == nil {
		t.Fatal("result.RaidMetrics is nil")
	}
	if result.RaidMetrics.Dps == nil {
		t.Fatal("result.RaidMetrics.Dps is nil")
	}
	if result.RaidMetrics.Dps.Avg <= 0 {
		t.Errorf("result.RaidMetrics.Dps.Avg = %v, want > 0", result.RaidMetrics.Dps.Avg)
	}
	if atomic.LoadInt32(&progressCalls) == 0 {
		t.Error("onProgress was not called")
	}
}
