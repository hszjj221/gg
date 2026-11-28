package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/hszjj221/gg/internal/agent"
	"github.com/hszjj221/gg/internal/app"
	"github.com/hszjj221/gg/internal/config"
	"github.com/hszjj221/gg/internal/proactive"
	"github.com/hszjj221/gg/internal/scheduler"
)

// daemonJobExecutor runs local digests or agent turns. Agent firings get a
// fresh scheduler/<job>-<time> session that can be reopened with gg resume.
type daemonJobExecutor struct {
	rt     *app.Runtime
	logger *slog.Logger
	cfg    config.Config
	// Tests may inject a fake; production builds a live source for each firing.
	digestSource proactive.DigestSource
}

func (e *daemonJobExecutor) Execute(ctx context.Context, job scheduler.Job) (string, string, error) {
	if job.ProactiveDigest {
		e.logger.Info("scheduled job started", "job", job.Name, "proactive_digest", true)
		source, err := proactive.ResolveDigestSource(e.cfg, e.digestSource)
		if err != nil {
			return "", "", err
		}
		result, err := proactive.RunDigest(ctx, proactive.DigestOptions{
			Profile: job.Profile, HomeDir: e.cfg.HomeDir, Now: time.Now(), Source: source,
		})
		return result.Summary, "", err
	}
	firedAt := time.Now()
	name := fmt.Sprintf("scheduler/%s-%s", sanitizeJobName(job.Name), firedAt.Format("20060102-150405"))
	e.logger.Info("scheduled job started", "job", job.Name, "session", name)
	ws, err := job.ResolveWorkspace(e.rt.WorkspaceRegistry(), e.rt.DefaultWorkspace())
	if err != nil {
		return "", "", fmt.Errorf("create scheduler session: %w", err)
	}
	snap, err := e.rt.CreateSessionInWorkspaceWithProfile(name, ws.ID, job.Profile)
	if err != nil {
		return "", "", fmt.Errorf("create scheduler session: %w", err)
	}
	approver := agent.UnattendedApprover{AllowOrdinary: job.AllowOrdinary}
	run, err := e.rt.StartTurnWithApprover(ctx, snap.SessionID, job.AgentPrompt(firedAt), approver)
	if err != nil {
		return "", snap.SessionPath, fmt.Errorf("start scheduled turn: %w", err)
	}
	result, err := run.Await(ctx)
	if err != nil {
		return "", snap.SessionPath, err
	}
	e.logger.Info("scheduled job finished", "job", job.Name, "session", name)
	return strings.TrimSpace(result.Content), snap.SessionPath, nil
}

// startScheduler loads persisted jobs and runs the scheduling loop in the
// background. Digest jobs bypass the daemon's agent runtime.
func newSchedulerChannel(cfg config.Config, rt *app.Runtime, logger *slog.Logger) (Channel, error) {
	store, err := scheduler.Open(cfg.Scheduler.Dir)
	if err != nil {
		return nil, fmt.Errorf("open scheduler store: %w", err)
	}
	sched := scheduler.New(store, &daemonJobExecutor{rt: rt, logger: logger, cfg: cfg},
		scheduler.WithErrorReporter(func(err error) {
			logger.Error("scheduled job failed", "error", err)
		}))
	return &schedulerChannel{sched: sched}, nil
}

type schedulerChannel struct {
	sched *scheduler.Scheduler
}

func (c *schedulerChannel) Name() string { return "scheduler" }

func (c *schedulerChannel) Run(ctx context.Context) error { return c.sched.Run(ctx) }
func sanitizeJobName(name string) string {
	var b strings.Builder
	lastDash := true // treat the start as a dash so leading junk is skipped
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
			lastDash = r == '-'
		default:
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "job"
	}
	if runes := []rune(s); len(runes) > 32 {
		s = string(runes[:32])
	}
	return s
}
