package app

import (
	"context"

	"github.com/hszjj221/gg/internal/agent"
	"github.com/hszjj221/gg/internal/tools"
)

// mediaTools registers the statically linked media ToolProvider.
// Client memoization and configuration remain host-owned.
func mediaTools() ToolProvider {
	return ToolProvider{Name: "media", Build: buildMediaTools}
}

func buildMediaTools(ctx context.Context, tc ToolContext) ([]agent.Tool, error) {
	// Media tools degrade to absent when the provider base URL is missing.
	cfg, enabled := tc.Config.MediaClientConfig()
	mclient := tc.Memoized.mediaClientFor(cfg, enabled)
	if mclient == nil {
		return nil, nil
	}
	return []agent.Tool{
		tools.NewImageGenerateTool(mclient),
		tools.NewTTSTool(mclient),
		tools.NewSTTToolWithRoots(mclient, []string{
			tc.Config.CWD,
			cfg.Dir,
		}),
	}, nil
}
