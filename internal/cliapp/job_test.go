package cliapp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hszjj221/gg/internal/agent"
	"github.com/hszjj221/gg/internal/cli"
	"github.com/hszjj221/gg/internal/config"
	"github.com/hszjj221/gg/internal/scheduler"
	"github.com/hszjj221/gg/internal/session"
	"github.com/hszjj221/gg/internal/workspace"
)

func jobTestOptions(dir string, stdout, stderr *strings.Builder) Options {
	return Options{
		CWD:     dir,
		HomeDir: filepath.Join(dir, "home"),
		Stdout:  stdout,
		Stderr:  stderr,
		ProviderFactory: func(config.Config) agent.Provider {
			return &appFakeProvider{}
		},
	}
}

func TestJobProactiveDigest(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags []string
		valid bool
	}{
		{"default personal", nil, true},
		{"explicit personal", []string{"--profile", "personal"}, true},
		{"coding rejected", []string{"--profile", "coding"}, false},
		{"empty rejected", []string{"--profile", ""}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr strings.Builder
			opts := jobTestOptions(t.TempDir(), &out, &stderr)
			opts.DigestSource = fakeDigestSource{}
			opts.ProviderFactory = func(config.Config) agent.Provider {
				t.Fatal("digest job constructed model provider")
				return nil
			}
			args := append([]string{"job", "add", "--proactive-digest", "--cron", "0 9 * * *", "--name", "digest"}, tc.flags...)
			code := Run(context.Background(), args, opts)
			if !tc.valid {
				if code == 0 || !strings.Contains(stderr.String(), "require profile personal") {
					t.Fatalf("invalid digest: exit=%d stderr=%s", code, stderr.String())
				}
				return
			}
			if code != 0 {
				t.Fatalf("add exit=%d stderr=%s", code, stderr.String())
			}
			cfg, err := resolveJobTestConfig(opts)
			if err != nil {
				t.Fatal(err)
			}
			store, err := scheduler.Open(cfg.Scheduler.Dir)
			if err != nil {
				t.Fatal(err)
			}
			job, err := findJob(store, "digest")
			if err != nil || !job.ProactiveDigest || job.Profile != config.ProfilePersonal || job.Prompt != "" {
				t.Fatalf("stored job=%+v err=%v", job, err)
			}
			out.Reset()
			if code := Run(context.Background(), []string{"job", "show", "digest"}, opts); code != 0 || !strings.Contains(out.String(), "proactive-digest: true") {
				t.Fatalf("show exit=%d stdout=%s stderr=%s", code, out.String(), stderr.String())
			}
			// Stored personal wins over the default coding CLI, before personal
			// setup, skill loading, session creation, or provider construction.
			for _, fail := range []bool{false, true} {
				out.Reset()
				stderr.Reset()
				if fail {
					if err := os.RemoveAll(filepath.Join(opts.HomeDir, ".gg", "proactive")); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(opts.HomeDir, ".gg", "proactive"), nil, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				code := Run(context.Background(), []string{"job", "run", "digest"}, opts)
				if (code != 0) != fail {
					t.Fatalf("run fail=%v exit=%d stderr=%s", fail, code, stderr.String())
				}
				records, err := store.ReadRuns(1)
				wantStatus := "ok"
				if fail {
					wantStatus = "error"
				} else if !strings.Contains(out.String(), "email_summary: Summarize") || !strings.Contains(out.String(), "no model; no outbound") {
					t.Fatalf("missing digest output: %s", out.String())
				}
				if err != nil || len(records) != 1 || records[0].Status != wantStatus || records[0].Summary == "" || records[0].SessionPath != "" || strings.Contains(records[0].Summary, "Stub ") {
					t.Fatalf("run records=%+v err=%v", records, err)
				}
			}
			// Production defaults must fail closed and persist the connection error.
			opts.DigestSource = nil
			out.Reset()
			stderr.Reset()
			if code := Run(context.Background(), []string{"job", "run", "digest"}, opts); code != 1 || !strings.Contains(stderr.String(), "google not connected") {
				t.Fatalf("disconnected exit=%d stderr=%s", code, stderr.String())
			}
			records, err := store.ReadRuns(1)
			if err != nil || len(records) != 1 || records[0].Status != "error" || records[0].Summary != strings.TrimSpace(stderr.String()) || !strings.Contains(records[0].Summary, "gg connect google") || records[0].SessionPath != "" || out.Len() != 0 {
				t.Fatalf("disconnected history=%+v err=%v stdout=%s", records, err, out.String())
			}
			if _, err := os.Stat(cfg.SessionDir); !os.IsNotExist(err) {
				t.Fatalf("digest created session directory: %v", err)
			}
		})
	}
}

func TestJobAddListShowRemove(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	code := Run(context.Background(), []string{"job", "add", "--in", "30m", "--name", "drink", "--allow-all", "remind me to drink water"}, opts)
	if code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	code = Run(context.Background(), []string{"job", "list"}, opts)
	if code != 0 {
		t.Fatalf("job list exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "drink") {
		t.Fatalf("job list missing job: %q", stdout.String())
	}

	// Extract the id from the add output is brittle; find by name via show.
	stdout.Reset()
	code = Run(context.Background(), []string{"job", "show", "drink"}, opts)
	if code != 0 {
		t.Fatalf("job show exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "remind me to drink water") {
		t.Fatalf("job show missing prompt: %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "allow-ordinary: true") {
		t.Fatalf("job show missing ordinary-tool opt-in: %q", stdout.String())
	}

	stdout.Reset()
	code = Run(context.Background(), []string{"job", "pause", "drink"}, opts)
	if code != 0 {
		t.Fatalf("job pause exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	code = Run(context.Background(), []string{"job", "list"}, opts)
	if code != 0 || strings.Contains(stdout.String(), "drink") {
		t.Fatalf("paused job should be hidden from default list: %q", stdout.String())
	}
	stdout.Reset()
	code = Run(context.Background(), []string{"job", "list", "--all"}, opts)
	if code != 0 || !strings.Contains(stdout.String(), "paused") {
		t.Fatalf("paused job should show with --all: %q", stdout.String())
	}
	stdout.Reset()
	code = Run(context.Background(), []string{"job", "resume", "drink"}, opts)
	if code != 0 {
		t.Fatalf("job resume exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	code = Run(context.Background(), []string{"job", "remove", "drink"}, opts)
	if code != 0 {
		t.Fatalf("job remove exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	code = Run(context.Background(), []string{"job", "list", "--all"}, opts)
	if code != 0 || strings.Contains(stdout.String(), "drink") {
		t.Fatalf("removed job should be gone: %q", stdout.String())
	}
}

func TestJobAddValidation(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		args []string
		code int
	}{
		{"bad cron", []string{"job", "add", "--cron", "bogus", "--name", "x", "prompt"}, 1},
		{"no schedule", []string{"job", "add", "--name", "x", "prompt"}, 2},
		{"two schedules", []string{"job", "add", "--cron", "* * * * *", "--in", "5m", "--name", "x", "prompt"}, 2},
		{"no prompt", []string{"job", "add", "--in", "5m", "--name", "x"}, 2},
		{"bad at", []string{"job", "add", "--at", "someday", "--name", "x", "prompt"}, 1},
		{"bad profile", []string{"job", "add", "--in", "5m", "--name", "x", "--profile", "garbage", "prompt"}, 2},
		{"unknown job", []string{"job", "show", "nope"}, 1},
	}
	for _, c := range cases {
		var stdout, stderr strings.Builder
		if code := Run(context.Background(), c.args, jobTestOptions(dir, &stdout, &stderr)); code != c.code {
			t.Errorf("%s: exit %d, want %d (stderr: %s)", c.name, code, c.code, stderr.String())
		}
	}
}

func TestJobAddProfile(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		flags      []string
	}{
		{name: "omitted"},
		{name: "empty", flags: []string{"--profile", ""}},
		{name: "blank", flags: []string{"--profile", "  "}},
		{name: "coding", flags: []string{"--profile", "coding"}, want: "coding"},
		{name: "personal", flags: []string{"--profile", "personal"}, want: "personal"},
		{name: "trimmed", flags: []string{"--profile", " personal "}, want: "personal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr strings.Builder
			opts := jobTestOptions(t.TempDir(), &stdout, &stderr)
			// The parent selector must not implicitly persist on a new job.
			args := append([]string{"--profile", "personal", "job", "add", "--in", "30m", "--name", "p"}, tc.flags...)
			if code := Run(context.Background(), append(args, "prompt"), opts); code != 0 {
				t.Fatalf("job add exit %d: %s", code, stderr.String())
			}
			cfg, err := resolveJobTestConfig(opts)
			if err != nil {
				t.Fatal(err)
			}
			store, err := scheduler.Open(cfg.Scheduler.Dir)
			if err != nil {
				t.Fatal(err)
			}
			job, err := findJob(store, "p")
			if err != nil {
				t.Fatal(err)
			}
			if job.Profile != tc.want {
				t.Fatalf("stored profile = %q, want %q", job.Profile, tc.want)
			}
			wantDisplay := tc.want
			if wantDisplay == "" {
				wantDisplay = "(inherit; daemon: coding)"
			}
			stdout.Reset()
			if code := Run(context.Background(), []string{"job", "show", "p"}, opts); code != 0 {
				t.Fatalf("job show exit %d: %s", code, stderr.String())
			}
			if !strings.Contains(stdout.String(), "profile:        "+wantDisplay+"\n") {
				t.Fatalf("job show missing profile %q: %s", wantDisplay, stdout.String())
			}
			stdout.Reset()
			if code := Run(context.Background(), []string{"job", "list"}, opts); code != 0 {
				t.Fatalf("job list exit %d: %s", code, stderr.String())
			}
			if !strings.Contains(stdout.String(), "PROFILE") || !strings.Contains(stdout.String(), wantDisplay) {
				t.Fatalf("job list missing profile: %s", stdout.String())
			}
		})
	}
}

func TestJobRunProfile(t *testing.T) {
	for _, tc := range []struct {
		name, parent, stored, want string
	}{
		{"legacy coding", "coding", "", "coding"},
		{"legacy personal", "personal", "", "personal"},
		{"stored personal wins", "coding", "personal", "personal"},
		{"stored coding wins", "personal", "coding", "coding"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr strings.Builder
			opts := jobTestOptions(t.TempDir(), &stdout, &stderr)
			provider := &appFakeProvider{}
			var profiles []string
			opts.ProviderFactory = func(cfg config.Config) agent.Provider {
				profiles = append(profiles, cfg.Profile)
				return provider
			}
			args := []string{"job", "add", "--in", "30m", "--name", "p"}
			if tc.stored != "" {
				args = append(args, "--profile", tc.stored)
			}
			if code := Run(context.Background(), append(args, "say hi"), opts); code != 0 {
				t.Fatalf("job add exit %d: %s", code, stderr.String())
			}
			if code := Run(context.Background(), []string{"--profile", tc.parent, "--no-skills", "job", "run", "p"}, opts); code != 0 {
				t.Fatalf("job run exit %d: %s", code, stderr.String())
			}
			if len(profiles) != 1 || profiles[0] != tc.want {
				t.Fatalf("provider profiles = %q, want [%s]", profiles, tc.want)
			}
			identity := "You are gg, a coding agent"
			if tc.want == config.ProfilePersonal {
				identity = "You are gg, the user's personal assistant"
			}
			if len(provider.requests) != 1 || !strings.Contains(provider.requests[0].Messages[0].Content, identity) {
				t.Fatalf("job run missing identity %q", identity)
			}
		})
	}
}

func TestJobAddCronAndAt(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	if code := Run(context.Background(), []string{"job", "add", "--cron", "0 9 * * *", "--name", "m", "morning"}, opts); code != 0 {
		t.Fatalf("cron add exit %d: %s", code, stderr.String())
	}
	if code := Run(context.Background(), []string{"job", "add", "--at", "2030-01-01 09:00", "--name", "o", "once"}, opts); code != 0 {
		t.Fatalf("at add exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	if code := Run(context.Background(), []string{"job", "list"}, opts); code != 0 {
		t.Fatalf("list exit %d", code)
	}
	if out := stdout.String(); !strings.Contains(out, "0 9 * * *") || !strings.Contains(out, "once") {
		t.Fatalf("list missing jobs: %q", out)
	}
}

func TestJobLogFiltersBeforeLimit(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	for _, name := range []string{"aaa", "bbb"} {
		if code := Run(context.Background(), []string{"job", "add", "--in", "30m", "--name", name, "prompt " + name}, opts); code != 0 {
			t.Fatalf("job add %s exit %d: %s", name, code, stderr.String())
		}
	}
	// Write 5 records for bbb (newest) and 1 older record for aaa directly.
	cfg, err := resolveJobTestConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scheduler.Open(cfg.Scheduler.Dir)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]scheduler.Job{}
	for _, j := range jobs {
		byName[j.Name] = j
	}
	base := time.Now().Add(-time.Hour)
	if err := store.AppendRun(scheduler.RunRecord{JobID: byName["aaa"].ID, JobName: "aaa", StartedAt: base, FinishedAt: base, Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		ts := base.Add(time.Duration(i+1) * time.Minute)
		if err := store.AppendRun(scheduler.RunRecord{JobID: byName["bbb"].ID, JobName: "bbb", StartedAt: ts, FinishedAt: ts, Status: "ok"}); err != nil {
			t.Fatal(err)
		}
	}

	// --limit 3 alone would only see bbb's records; filtering first must
	// still find aaa's older record.
	stdout.Reset()
	if code := Run(context.Background(), []string{"job", "log", "--job", "aaa", "--limit", "3"}, opts); code != 0 {
		t.Fatalf("job log exit %d: %s", code, stderr.String())
	}
	if out := stdout.String(); !strings.Contains(out, "aaa") {
		t.Fatalf("job log --job aaa --limit 3 missing aaa's record: %q", out)
	}
}

func TestJobLogRemovedJob(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	if code := Run(context.Background(), []string{"job", "add", "--in", "30m", "--name", "gone", "prompt"}, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	cfg, err := resolveJobTestConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scheduler.Open(cfg.Scheduler.Dir)
	if err != nil {
		t.Fatal(err)
	}
	jobs, _ := store.List()
	id := jobs[0].ID
	ts := time.Now()
	if err := store.AppendRun(scheduler.RunRecord{JobID: id, JobName: "gone", StartedAt: ts, FinishedAt: ts, Status: "ok", Summary: "did it"}); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := Run(context.Background(), []string{"job", "remove", "gone"}, opts); code != 0 {
		t.Fatalf("job remove exit %d: %s", code, stderr.String())
	}
	// The audit log must stay accessible by id and by name after removal.
	for _, ref := range []string{id, "gone"} {
		stdout.Reset()
		stderr.Reset()
		if code := Run(context.Background(), []string{"job", "log", "--job", ref}, opts); code != 0 {
			t.Fatalf("job log --job %s exit %d: %s", ref, code, stderr.String())
		}
		if out := stdout.String(); !strings.Contains(out, "did it") {
			t.Fatalf("job log --job %s missing removed job's record: %q", ref, out)
		}
	}
}

func TestJobResumePastDueOnce(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	// A once job scheduled in the past: Add keeps it, RefreshNext yields nil.
	if code := Run(context.Background(), []string{"job", "add", "--at", "2020-01-01 00:00", "--name", "late", "prompt"}, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	if code := Run(context.Background(), []string{"job", "pause", "late"}, opts); code != 0 {
		t.Fatalf("job pause exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	if code := Run(context.Background(), []string{"job", "resume", "late"}, opts); code != 0 {
		t.Fatalf("job resume exit %d: %s", code, stderr.String())
	}
	if out := stdout.String(); !strings.Contains(out, "will fire immediately") {
		t.Fatalf("resume of past-due once job should fire immediately: %q", out)
	}
	cfg, err := resolveJobTestConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scheduler.Open(cfg.Scheduler.Dir)
	if err != nil {
		t.Fatal(err)
	}
	jobs, _ := store.List()
	if len(jobs) != 1 || jobs[0].NextRun == nil {
		t.Fatalf("resumed once job has no NextRun: %+v", jobs)
	}
}

func TestJobResumeAlreadyRanOnce(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	if code := Run(context.Background(), []string{"job", "add", "--in", "30m", "--name", "done", "prompt"}, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	cfg, err := resolveJobTestConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scheduler.Open(cfg.Scheduler.Dir)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a completed run, then pause.
	if err := store.Update(func(jobs *[]scheduler.Job) error {
		(*jobs)[0].RunCount = 1
		(*jobs)[0].Enabled = false
		(*jobs)[0].NextRun = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"job", "resume", "done"}, opts); code == 0 {
		t.Fatalf("resume of an already-ran once job should fail, output: %q", stdout.String())
	}
	if out := stderr.String(); !strings.Contains(out, "already ran") {
		t.Fatalf("expected 'already ran' error, got: %q", out)
	}
}

func TestJobAddRecordsWorkspace(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	if code := Run(context.Background(), []string{"job", "add", "--in", "30m", "--name", "w", "prompt"}, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	if code := Run(context.Background(), []string{"job", "show", "w"}, opts); code != 0 {
		t.Fatalf("job show exit %d: %s", code, stderr.String())
	}
	if out := stdout.String(); !strings.Contains(out, dir) {
		t.Fatalf("job show should display the creating workspace %q: %q", dir, out)
	}
}

func TestJobRunAppliesTimeout(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)
	opts.ProviderFactory = func(config.Config) agent.Provider {
		return &blockingProvider{}
	}

	if code := Run(context.Background(), []string{"job", "add", "--in", "30m", "--name", "t", "--timeout", "1s", "say hi"}, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	start := time.Now()
	if code := Run(context.Background(), []string{"job", "run", "t"}, opts); code == 0 {
		t.Fatalf("blocking job run should fail after the timeout")
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Fatalf("job run took %v, timeout was not applied", elapsed)
	}
	// The run record must be marked as a timeout.
	cfg, err := resolveJobTestConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scheduler.Open(cfg.Scheduler.Dir)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := store.ReadRuns(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Status != "timeout" {
		t.Fatalf("run records = %+v, want one timeout record", recs)
	}
}

type timeoutDigestSource struct{}

func (timeoutDigestSource) EmailSummary(ctx context.Context, _ time.Time) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		return "missing job deadline", nil
	}
	<-ctx.Done()
	return "", ctx.Err()
}

func (timeoutDigestSource) CalendarReminder(context.Context, time.Time) (string, error) {
	return "no calendar events", nil
}

func TestManualDigestJobAppliesTimeout(t *testing.T) {
	var stdout, stderr strings.Builder
	opts := jobTestOptions(t.TempDir(), &stdout, &stderr)
	opts.DigestSource = timeoutDigestSource{}
	ctx := context.Background()
	args := []string{"job", "add", "--in", "30m", "--name", "digest", "--proactive-digest", "--timeout", "35ms"}
	if code := Run(ctx, args, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(ctx, []string{"job", "run", "digest"}, opts); code != 1 {
		t.Fatalf("job run exit %d, want timeout failure; stdout=%q, stderr=%q", code, stdout.String(), stderr.String())
	}
	cfg, err := resolveJobTestConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scheduler.Open(cfg.Scheduler.Dir)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := store.ReadRuns(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Status != "timeout" || recs[0].SessionPath != "" {
		t.Fatalf("run records = %+v, want one digest timeout without an agent session", recs)
	}
}

func TestJobRunNoSkills(t *testing.T) {
	t.Setenv("GG_SESSION_DIR", "")
	dir := t.TempDir()
	writeAppSkill(t, filepath.Join(dir, ".agents", "skills", "discovery"), "---\nname: discovery\ndescription: manual-job-skill-marker\n---\n# Fixture\n")
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)
	prov := &skillSpyProvider{}
	opts.ProviderFactory = func(config.Config) agent.Provider { return prov }

	if code := Run(context.Background(), []string{"job", "add", "--in", "30m", "--name", "t", "say hi"}, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{"enabled", []string{"job", "run", "t"}, true},
		{"disabled", []string{"--no-skills", "job", "run", "t"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			prov.seenSkills = false
			if code := Run(context.Background(), tc.args, opts); code != 0 {
				t.Fatalf("job run exit %d: %s", code, stderr.String())
			}
			if prov.seenSkills != tc.want {
				t.Fatalf("model request included skill: %v, want %v", prov.seenSkills, tc.want)
			}
		})
	}
}

// resolveJobTestConfig re-resolves the test config so tests can open the
// scheduler store directly.
func resolveJobTestConfig(opts Options) (config.Config, error) {
	return config.Resolve(config.Options{
		CWD:     opts.CWD,
		HomeDir: opts.HomeDir,
	})
}

// blockingProvider waits for ctx cancellation, exercising job timeouts.
type blockingProvider struct{}

func (p *blockingProvider) Complete(ctx context.Context, req agent.Request, onEvent func(agent.Event)) (agent.AssistantMessage, error) {
	<-ctx.Done()
	return agent.AssistantMessage{}, ctx.Err()
}

// skillSpyProvider records whether any skill content reached the request.
type skillSpyProvider struct {
	seenSkills bool
}

func (p *skillSpyProvider) Complete(ctx context.Context, req agent.Request, onEvent func(agent.Event)) (agent.AssistantMessage, error) {
	for _, m := range req.Messages {
		if strings.Contains(m.Content, "manual-job-skill-marker") {
			p.seenSkills = true
		}
	}
	if onEvent != nil {
		onEvent(agent.Event{Type: agent.EventTextDelta, Text: "hello"})
	}
	return agent.AssistantMessage{
		Message: agent.Message{Role: agent.RoleAssistant, Content: "hello",
			ContentBlocks: []agent.ContentBlock{{Type: agent.ContentText, Text: "hello"}}},
		StopReason: agent.StopReasonEndTurn,
	}, nil
}

func TestJobRunExecutesTurn(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	if code := Run(context.Background(), []string{"job", "add", "--in", "5m", "--name", "t", "say hi"}, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"job", "run", "t"}, opts); code != 0 {
		t.Fatalf("job run exit %d: %s", code, stderr.String())
	}
	if got := stdout.String(); got != "hello\n" {
		t.Fatalf("job run stdout = %q, want %q", got, "hello\n")
	}
}

func TestJobPromptFallback(t *testing.T) {
	// A prompt starting with "job" but not a subcommand stays a prompt.
	args, err := cli.Parse([]string{"job", "well", "done"})
	if err != nil {
		t.Fatal(err)
	}
	if args.Command != cli.CommandRun || args.Prompt != "job well done" {
		t.Fatalf("got command %q prompt %q", args.Command, args.Prompt)
	}
	args, err = cli.Parse([]string{"job", "add", "--in", "5m", "x"})
	if err != nil {
		t.Fatal(err)
	}
	if args.Command != cli.CommandJob {
		t.Fatalf("got command %q, want job", args.Command)
	}
}

func TestJobAddBindsWorkspaceID(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	opts := jobTestOptions(dir, &stdout, &stderr)

	// Register the job's CWD as a workspace so the add path can bind it.
	reg, err := workspace.Load(opts.HomeDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := reg.Add("homebase", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Save(); err != nil {
		t.Fatal(err)
	}

	if code := Run(context.Background(), []string{"job", "add", "--in", "30m", "--name", "w", "prompt"}, opts); code != 0 {
		t.Fatalf("job add exit %d: %s", code, stderr.String())
	}
	cfg, err := resolveJobTestConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scheduler.Open(cfg.Scheduler.Dir)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("listed %d jobs, want 1", len(jobs))
	}
	if jobs[0].WorkspaceID != ws.ID {
		t.Fatalf("WorkspaceID = %q, want %q", jobs[0].WorkspaceID, ws.ID)
	}
	// The legacy dir field is still recorded alongside the ID.
	if jobs[0].Workspace != dir {
		t.Fatalf("Workspace = %q, want legacy dir %q", jobs[0].Workspace, dir)
	}
}

func TestManualJobRunUsesWorkspaceBinding(t *testing.T) {
	t.Setenv("GG_SESSION_DIR", "")
	for _, tc := range []struct {
		name    string
		binding string
	}{
		{name: "stable id wins over legacy path", binding: "id"},
		{name: "legacy registered root", binding: "legacy"},
		{name: "unregistered legacy root uses caller", binding: "unknown root"},
		{name: "unbound job uses caller", binding: "unbound"},
		{name: "missing stable id fails without legacy fallback", binding: "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caller, project := t.TempDir(), t.TempDir()
			for root, marker := range map[string]string{
				caller:  "caller_workspace_instructions",
				project: "job_workspace_instructions",
			} {
				if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(marker), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr strings.Builder
			opts := jobTestOptions(caller, &stdout, &stderr)
			callerRegistration, err := workspace.EnsureDefaultWorkspace(opts.HomeDir, caller)
			if err != nil {
				t.Fatal(err)
			}
			projectRegistration, err := workspace.EnsureDefaultWorkspace(opts.HomeDir, project)
			if err != nil {
				t.Fatal(err)
			}
			callerWorkspace, projectWorkspace := callerRegistration.Workspace, projectRegistration.Workspace
			cfg, err := resolveJobTestConfig(opts)
			if err != nil {
				t.Fatal(err)
			}
			store, err := scheduler.Open(cfg.Scheduler.Dir)
			if err != nil {
				t.Fatal(err)
			}
			job := scheduler.Job{
				ID: "job-workspace", Name: "check workspace", Kind: scheduler.KindOnce,
				Schedule: time.Now().Add(time.Hour).Format(time.RFC3339),
				Prompt:   "check workspace", Workspace: project,
			}
			wantRoot, wantID := projectWorkspace.Root, projectWorkspace.ID
			switch tc.binding {
			case "id":
				job.WorkspaceID, job.Workspace = projectWorkspace.ID, caller
			case "unknown root":
				job.Workspace = t.TempDir()
				wantRoot, wantID = callerWorkspace.Root, callerWorkspace.ID
			case "unbound":
				job.Workspace = ""
				wantRoot, wantID = callerWorkspace.Root, callerWorkspace.ID
			case "missing":
				job.WorkspaceID = "w_missing"
			}
			if err := store.Update(func(jobs *[]scheduler.Job) error {
				*jobs = append(*jobs, job)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			var providerCWD string
			provider := &appFakeProvider{}
			opts.ProviderFactory = func(cfg config.Config) agent.Provider {
				providerCWD = cfg.CWD
				return provider
			}
			code := Run(context.Background(), []string{"job", "run", job.ID}, opts)
			if tc.binding == "missing" {
				if code == 0 || providerCWD != "" || !strings.Contains(stderr.String(), "w_missing") {
					t.Fatalf("removed workspace: exit %d, provider cwd %q, stderr %q", code, providerCWD, stderr.String())
				}
				return
			}
			if code != 0 || providerCWD != wantRoot {
				t.Fatalf("exit %d, provider cwd %q, want %q, stderr %q", code, providerCWD, wantRoot, stderr.String())
			}
			wantInstructions := "job_workspace_instructions"
			if wantID == callerWorkspace.ID {
				wantInstructions = "caller_workspace_instructions"
			}
			if len(provider.requests) != 1 || !slices.ContainsFunc(provider.requests[0].Messages, func(message agent.Message) bool {
				return message.Role == agent.RoleSystem && strings.Contains(message.Content, wantInstructions)
			}) {
				t.Fatalf("model request did not use workspace instructions %q", wantInstructions)
			}
			runs, err := store.ReadRuns(0)
			if err != nil || len(runs) != 1 || runs[0].Status != "ok" {
				t.Fatalf("run history = %+v, %v", runs, err)
			}
			loaded, err := session.Load(runs[0].SessionPath)
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Header.CWD != wantRoot || loaded.Header.WorkspaceID != wantID {
				t.Fatalf("session workspace: cwd %q id %q, want %q %q", loaded.Header.CWD, loaded.Header.WorkspaceID, wantRoot, wantID)
			}
		})
	}
}
