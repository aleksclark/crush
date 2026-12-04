package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/charmbracelet/crush/internal/agent/tools"
	"github.com/charmbracelet/crush/internal/commandpolicy"
	"github.com/charmbracelet/crush/internal/config"
	"github.com/charmbracelet/crush/internal/permission"
	"github.com/charmbracelet/crush/plugin"
	"github.com/stretchr/testify/require"
)

func TestHookApprovalCannotWidenCommandPolicy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	perms := permission.NewPermissionService(dir, true, nil)
	policy, err := commandpolicy.Parse(strings.NewReader(`{"allowed_commands":["curl"]}`))
	require.NoError(t, err)
	for _, selected := range []commandpolicy.Policy{{}, policy} {
		inner := tools.NewBashTool(perms, dir, &config.Attribution{}, "test", selected)
		// Hooks can rewrite input and approve permission, not replace blockers.
		runner := newRunner(t, `echo '{"decision":"allow"}'`)
		tool := newHookedTool(inner, runner)
		ctx := context.WithValue(t.Context(), tools.SessionIDContextKey, "policy-hooks")
		input, _ := json.Marshal(tools.BashParams{Command: "wget --version"})
		resp, err := tool.Run(ctx, fantasy.ToolCall{ID: "policy", Name: "bash", Input: string(input)})
		require.NoError(t, err)
		require.Contains(t, resp.Content, "not allowed for security reasons")
	}
}

func TestWorkspaceAndChildConfigCannotSelectPolicy(t *testing.T) {
	dir := t.TempDir()
	// This is deliberately a workspace-config shaped object, never an operator
	// file. No config loader or environment lookup has access to Policy fields.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "crush.json"), []byte(`{"permissions":{"allowed_commands":["curl"],"allowed_tools":["bash"]}}`), 0o644))
	t.Setenv("CRUSH_COMMAND_POLICY", filepath.Join(dir, "crush.json"))
	t.Setenv("CRUSH_ALLOWED_COMMANDS", "curl")
	perms := permission.NewPermissionService(dir, true, nil)
	tool := tools.NewBashTool(perms, dir, &config.Attribution{}, "test")
	ctx := context.WithValue(t.Context(), tools.SessionIDContextKey, "policy-child")
	for _, command := range []string{"curl --version", "CRUSH_COMMAND_POLICY=crush.json curl --version", "permissions allowed_commands curl; curl --version"} {
		input, _ := json.Marshal(tools.BashParams{Command: command})
		resp, err := tool.Run(ctx, fantasy.ToolCall{ID: "policy", Name: "bash", Input: string(input)})
		require.NoError(t, err)
		require.Contains(t, resp.Content, "not allowed for security reasons")
	}
}

func TestParentAndSubagentUseCapturedPolicy(t *testing.T) {
	t.Parallel()
	policy, err := commandpolicy.Parse(strings.NewReader(`{"allowed_commands":["curl"]}`))
	require.NoError(t, err)
	cfg := &config.Config{Options: &config.Options{Attribution: &config.Attribution{}}}
	store := config.NewTestStore(cfg)
	c := &coordinator{cfg: store, permissions: permission.NewPermissionService(t.TempDir(), true, nil), commandPolicy: policy, pluginApp: &plugin.App{}}
	agentCfg := config.Agent{AllowedTools: []string{"bash"}}
	for _, build := range []func(context.Context, config.Agent) ([]fantasy.AgentTool, error){
		func(ctx context.Context, a config.Agent) ([]fantasy.AgentTool, error) {
			return c.buildTools(ctx, a, false)
		},
		c.buildSubAgentTools,
	} {
		// A caller context carrying a different policy must not replace the
		// coordinator's startup snapshot when tools are rebuilt.
		rebuilt, err := build(commandpolicy.WithContext(t.Context(), commandpolicy.Policy{}), agentCfg)
		require.NoError(t, err)
		require.Len(t, rebuilt, 1)
		require.NotContains(t, rebuilt[0].Info().Description, "chrome, curl,")
		require.Contains(t, rebuilt[0].Info().Description, "wget")
		input, _ := json.Marshal(tools.BashParams{Command: "wget --version"})
		resp, err := rebuilt[0].Run(context.WithValue(t.Context(), tools.SessionIDContextKey, "policy-parent"), fantasy.ToolCall{ID: "policy", Name: "bash", Input: string(input)})
		require.NoError(t, err)
		require.Contains(t, resp.Content, "not allowed for security reasons")
	}
}
