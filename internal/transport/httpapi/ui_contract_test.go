package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/hszjj221/gg/internal/agent"
	"github.com/hszjj221/gg/internal/app"
)

// TestUIContractServer is a child process of ui/tests/http-contract.test.mjs.
// Keeping it in the test binary allows the client to exercise real HTTP and
// SSE without installing the daemon or configuring a model account.
func TestUIContractServer(t *testing.T) {
	if os.Getenv("GG_TEST_UI_CONTRACT") != "1" {
		t.Skip("started by the UI contract test")
	}
	handler := testHandlerWithProvider(t, "ui-contract-token", contractProvider{}, app.ManagerOptions{MaxEventsPerRun: 8})
	server := httptest.NewServer(handler)
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})
	fmt.Fprintln(os.Stdout, "gg-contract:", server.URL)
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatal(err)
	}
}

type contractProvider struct{}

func (contractProvider) Complete(ctx context.Context, request agent.Request, emit func(agent.Event)) (agent.AssistantMessage, error) {
	if len(request.Messages) > 0 && request.Messages[len(request.Messages)-1].Role == agent.RoleUser {
		if request.Messages[len(request.Messages)-1].Content == "expire replay" {
			for range 16 {
				emit(agent.Event{Type: agent.EventTextDelta, Text: "fixture delta"})
			}
			return agent.AssistantMessage{}, fmt.Errorf("fixture provider failure")
		}
		return agent.AssistantMessage{
			Message: agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{
				ID: "contract-write", Name: "write", Arguments: []byte(`{"path":"contract.txt","content":"fixture"}`),
			}}},
			StopReason: agent.StopReasonToolUse,
		}, nil
	}
	emit(agent.Event{Type: agent.EventTextDelta, Text: "ok"})
	return fakeProvider{}.Complete(ctx, request, emit)
}
