package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/crush/internal/commandpolicy"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestCommandPolicyStartupFailClosed(t *testing.T) {
	for _, tc := range []struct{ name, path, mode string }{
		{"empty", "", ""}, {"relative", "policy.json", ""}, {"missing", "/missing/crush-policy.json", ""}, {"server", "/missing/policy", "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CRUSH_CLIENT_SERVER", tc.mode)
			cmd := &cobra.Command{Use: "run"}
			cmd.SetContext(context.Background())
			cmd.Flags().String("command-policy", "", "")
			require.NoError(t, cmd.Flags().Set("command-policy", tc.path))
			require.Error(t, loadCommandPolicy(cmd, nil))
			require.Contains(t, commandpolicy.FromContext(cmd.Context()).DeniedCommands(), "curl")
		})
	}
}

func TestCommandPolicyLoadReadOnlyMount(t *testing.T) {
	// Linux container acceptance supplies a root-owned directory outside /tmp.
	dir := os.Getenv("CRUSH_POLICY_TEST_OPERATOR_DIR")
	if dir == "" {
		t.Skip("requires operator-owned Linux test mount")
	}
	path := filepath.Join(dir, "policy.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"allowed_commands":["curl"]}`), 0o644))
	projected := filepath.Join(dir, "projected.json")
	require.NoError(t, os.Symlink(path, projected))
	cmd := &cobra.Command{Use: "run"}
	cmd.SetContext(context.Background())
	cmd.Flags().String("command-policy", "", "")
	require.NoError(t, cmd.Flags().Set("command-policy", projected))
	require.NoError(t, loadCommandPolicy(cmd, nil))
	require.NotContains(t, commandpolicy.FromContext(cmd.Context()).DeniedCommands(), "curl")
	// Later file changes or child environment cannot replace the captured value.
	require.NoError(t, os.WriteFile(path, []byte(`{"allowed_commands":["wget"]}`), 0o644))
	t.Setenv("CRUSH_COMMAND_POLICY", path)
	require.NotContains(t, commandpolicy.FromContext(cmd.Context()).DeniedCommands(), "curl")
	require.Contains(t, commandpolicy.FromContext(cmd.Context()).DeniedCommands(), "wget")
	for _, input := range []string{`{"allowed_commands":["*"]}`, `{"unknown":[]}`, `{"allowed_commands":["curl"]} trailing`} {
		require.NoError(t, os.WriteFile(path, []byte(input), 0o644))
		_, err := commandpolicy.Load(path)
		require.Error(t, err)
	}
	// Ensure oversize whitespace is rejected, not silently truncated.
	require.NoError(t, os.WriteFile(path, []byte(`{}`+strings.Repeat(" ", 65536)), 0o644))
	_, err := commandpolicy.Load(path)
	require.Error(t, err)
}
