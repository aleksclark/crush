package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/crush/internal/commandpolicy"
	"github.com/charmbracelet/crush/internal/config"
	"github.com/charmbracelet/crush/internal/shell"
	"github.com/stretchr/testify/require"
)

func TestCommandPolicyExecution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("actual POSIX curl/source/symlink execution covered on Linux and macOS")
	}
	curl, err := exec.LookPath("curl")
	require.NoError(t, err, "actual curl required for execution tests")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("policy-http-ok"))
	}))
	defer server.Close()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "nested"), []byte("curl -q -s --noproxy '*' "+server.URL), 0o755))
	require.NoError(t, os.Symlink(curl, filepath.Join(dir, "alternate")))
	policy, err := commandpolicy.Parse(strings.NewReader(`{"allowed_commands":["curl"]}`))
	require.NoError(t, err)
	for _, allowed := range []bool{false, true} {
		selected := commandpolicy.Policy{}
		if allowed {
			selected = policy
		}
		perms := &recordingPermissionService{allow: true}
		tool := NewBashTool(perms, dir, &config.Attribution{}, "test", selected)
		for _, bg := range []bool{false, true} {
			for _, command := range []string{"curl -q -s --noproxy '*' " + server.URL, curl + " -q -s --noproxy '*' " + server.URL, "echo $(curl -q -s --noproxy '*' " + server.URL + ")", "./nested", "./alternate -q -s --noproxy '*' " + server.URL} {
				before := requests.Load()
				resp := runBashTool(t, tool, context.WithValue(t.Context(), SessionIDContextKey, "policy"), BashParams{Command: command, RunInBackground: bg})
				if allowed {
					require.Contains(t, resp.Content, "policy-http-ok")
					require.Greater(t, requests.Load(), before)
				} else {
					require.Contains(t, resp.Content, "not allowed for security reasons")
					require.Equal(t, before, requests.Load())
				}
			}
		}
		for _, command := range []string{"wget --version", "nc -h", "sudo --version", "brew install blocked", "/usr/bin/go test -exec blocked"} {
			resp := runBashTool(t, tool, context.WithValue(t.Context(), SessionIDContextKey, "policy"), BashParams{Command: command})
			require.Contains(t, resp.Content, "not allowed for security reasons")
		}
	}
	// An operator exception is not permission approval.
	denied := &recordingPermissionService{allow: false}
	tool := NewBashTool(denied, dir, &config.Attribution{}, "test", policy)
	before := requests.Load()
	resp := runBashTool(t, tool, context.WithValue(t.Context(), SessionIDContextKey, "policy"), BashParams{Command: "curl " + server.URL})
	require.True(t, resp.IsError)
	require.Equal(t, before, requests.Load())
	// Auto-background retains the exact blockers after the caller returns.
	for _, selected := range []commandpolicy.Policy{{}, policy} {
		tool := NewBashTool(&recordingPermissionService{allow: true}, dir, &config.Attribution{}, "test", selected)
		resp := runBashTool(t, tool, context.WithValue(t.Context(), SessionIDContextKey, "policy"), BashParams{Command: "sleep 1.2; curl -q -s --noproxy '*' " + server.URL, AutoBackgroundAfter: 1})
		var meta BashResponseMetadata
		require.NoError(t, json.Unmarshal([]byte(resp.Metadata), &meta))
		require.NotEmpty(t, meta.ShellID)
		job, ok := shell.GetBackgroundShellManager().Get(meta.ShellID)
		require.True(t, ok)
		require.Eventually(t, func() bool { _, _, done, _ := job.GetOutput(); return done }, 5*time.Second, 20*time.Millisecond)
		out, stderr, _, execErr := job.GetOutput()
		if len(selected.DeniedCommands()) == len((commandpolicy.Policy{}).DeniedCommands()) {
			require.Contains(t, formatOutput(out, stderr, execErr), "not allowed")
		} else {
			require.Contains(t, out, "policy-http-ok")
		}
		shell.GetBackgroundShellManager().Remove(meta.ShellID)
	}
}
