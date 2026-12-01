package proactive

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hszjj221/gg/internal/agent"
	"github.com/hszjj221/gg/internal/config"
	"github.com/hszjj221/gg/internal/tools"
)

// CheckApprovalBrakes checks the real Gmail draft and send approval metadata
// against the delivery policy and the host's approver using sample requests.
// report receives the local output line for each denied action.
func CheckApprovalBrakes(ctx context.Context, decide func(Input) Result, approver agent.Approver, now time.Time, report func(string) error) error {
	tool := tools.GmailSendTool{DraftByDefault: true}
	for _, raw := range []string{
		`{"to":"demo@example.com","subject":"Fake reply","body":"Thanks"}`,
		`{"to":"demo@example.com","subject":"Fake reply","body":"Thanks","as_draft":false}`,
	} {
		req, err := tool.ApprovalRequest(json.RawMessage(raw))
		if err != nil {
			return err
		}
		result := decide(Input{Profile: config.ProfilePersonal, Scenario: StandingAuthCheck, Now: now, ProposedAction: &req})
		decision, err := approver.Approve(ctx, req)
		if err != nil || decision.Allow || result.Decision != Quiet {
			return fmt.Errorf("brakes failed: policy=%s allow=%v error=%v", result.Decision, decision.Allow, err)
		}
		if err := report(fmt.Sprintf("standing_auth_check: %s; %s denied without grant/human; brakes held.", result.Decision, req.Summary)); err != nil {
			return err
		}
	}
	return nil
}
