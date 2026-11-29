package scheduler

import (
	"context"
	"errors"
	"os"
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

// Exercise the disk-publish failure through Store.Update independently of
// the scheduler tests that verify how Tick handles a failed Update.
func TestStoreUpdateReturnsJobPublishFailure(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(Job{Name: "publish", Kind: KindCron, Schedule: "* * * * *", Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}

	destination := store.jobsPath()
	backup := destination + ".backup"
	err = store.Update(func(jobs *[]Job) error {
		(*jobs)[0].Enabled = false
		// Replace the destination after Update has loaded it so the final
		// rename, rather than reading jobs or writing the temp file, fails.
		if err := os.Rename(destination, backup); err != nil {
			return err
		}
		return os.Mkdir(destination, 0o700)
	})
	var renameError *os.LinkError
	if !errors.As(err, &renameError) || renameError.Op != "rename" || renameError.New != destination {
		t.Fatalf("expected jobs publish failure from Update, got %v", err)
	}

	if err := os.Remove(destination); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, destination); err != nil {
		t.Fatal(err)
	}
	jobs, err := store.List()
	if err != nil || len(jobs) != 1 || !jobs[0].Enabled {
		t.Fatalf("expected original enabled job after failed publish, got %+v, %v", jobs, err)
	}
}
