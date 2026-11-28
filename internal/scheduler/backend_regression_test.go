package scheduler

import (
	"context"
	"strings"
	"testing"
	"time"
)

type reviewExecutor struct{ called chan struct{} }

func (e reviewExecutor) Execute(context.Context, Job) (string, string, error) {
	e.called <- struct{}{}
	return "done", "", nil
}

// The next minute is in year 10000, beyond time.Time's JSON range. Tick
// reaches the save only after acquiring any new claims.
func lastEncodableCronMinute() time.Time {
	return time.Date(9999, 12, 31, 23, 59, 0, 0, time.UTC)
}

func TestFailedSaveReleasesRunningClaim(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Add(Job{Name: "review", Kind: KindCron, Schedule: "* * * * *", Prompt: "hi", Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	err = store.Update(func(js *[]Job) error { past := now.Add(-time.Minute); (*js)[0].NextRun = &past; return nil })
	if err != nil {
		t.Fatal(err)
	}
	exec := reviewExecutor{called: make(chan struct{}, 1)}
	sched := New(store, exec)
	sched.clock = lastEncodableCronMinute
	if err = sched.Tick(context.Background()); err == nil || !strings.Contains(err.Error(), "encode jobs") {
		t.Fatalf("expected save encoding failure after claiming the job, got %v", err)
	}
	sched.clock = func() time.Time { return now }
	if err = sched.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exec.called:
	case <-time.After(5 * time.Second):
		t.Fatal("job did not execute after storage recovered")
	}
	sched.workers.Wait()
	sched.mu.Lock()
	defer sched.mu.Unlock()
	if len(sched.running) != 0 {
		t.Fatal("executor claim was not released")
	}
}

func TestFailedTickPreservesExistingBusyClaim(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.Add(Job{Name: "busy", Kind: KindCron, Schedule: "* * * * *", Prompt: "hi", Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err = store.Update(func(js *[]Job) error { past := now.Add(-time.Minute); (*js)[0].NextRun = &past; return nil }); err != nil {
		t.Fatal(err)
	}
	sched := New(store, reviewExecutor{called: make(chan struct{}, 1)})
	sched.clock = lastEncodableCronMinute
	sched.running[job.ID] = struct{}{}
	if err = sched.Tick(context.Background()); err == nil || !strings.Contains(err.Error(), "encode jobs") {
		t.Fatalf("expected save encoding failure with busy job, got %v", err)
	}
	sched.mu.Lock()
	_, busy := sched.running[job.ID]
	sched.mu.Unlock()
	if !busy {
		t.Fatal("existing executor lost its claim")
	}
}
