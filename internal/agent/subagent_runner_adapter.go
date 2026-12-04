package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"charm.land/fantasy"
	"github.com/charmbracelet/crush/internal/agent/prompt"
	"github.com/charmbracelet/crush/internal/agent/tools"
	"github.com/charmbracelet/crush/internal/config"
	"github.com/charmbracelet/crush/plugin"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

// SubAgentRunnerAdapter adapts coordinator sub-agent execution to plugin.SubAgentRunner.
type SubAgentRunnerAdapter struct {
	coordinator *coordinator

	mu sync.RWMutex
}

// NewSubAgentRunnerAdapter creates a new adapter for sub-agent execution.
func NewSubAgentRunnerAdapter() *SubAgentRunnerAdapter {
	return &SubAgentRunnerAdapter{}
}

// SetCoordinator sets the coordinator reference.
// This is called after the coordinator is fully initialized.
func (a *SubAgentRunnerAdapter) SetCoordinator(c *coordinator) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.coordinator = c
}

// RunSubAgent executes a sub-agent with the given options.
func (a *SubAgentRunnerAdapter) RunSubAgent(ctx context.Context, opts plugin.SubAgentOptions) (string, error) {
	a.mu.RLock()
	c := a.coordinator
	a.mu.RUnlock()

	if c == nil {
		return "", errors.New("coordinator not initialized")
	}

	// Get session and message IDs from context.
	sessionID := tools.GetSessionFromContext(ctx)
	if sessionID == "" {
		return "", errors.New("session id missing from context")
	}

	messageID := tools.GetMessageFromContext(ctx)
	if messageID == "" {
		return "", errors.New("message id missing from context")
	}

	// Build tools list for the sub-agent.
	allowedTools := opts.AllowedTools
	if allowedTools == nil {
		// Inherit all tools from parent.
		allowedTools = c.getAllToolNames(ctx)
	}

	// Filter out disallowed tools.
	if len(opts.DisallowedTools) > 0 {
		filtered := make([]string, 0, len(allowedTools))
		for _, t := range allowedTools {
			if !slices.Contains(opts.DisallowedTools, t) {
				filtered = append(filtered, t)
			}
		}
		allowedTools = filtered
	}

	// Create a temporary agent config for the sub-agent.
	agentCfg := config.Agent{
		Model:        config.SelectedModelTypeLarge,
		Name:         opts.Name,
		AllowedTools: allowedTools,
	}

	// Build the sub-agent with custom system prompt.
	subAgent, err := c.buildSubAgentWithPrompt(ctx, opts.SystemPrompt, agentCfg)
	if err != nil {
		return "", fmt.Errorf("build sub-agent: %w", err)
	}

	// Create sub-agent session.
	toolCallID := "subagent-" + uuid.NewString()
	agentToolSessionID := c.sessions.CreateAgentToolSessionID(messageID, toolCallID)
	session, err := c.sessions.CreateTaskSession(ctx, agentToolSessionID, sessionID, "SubAgent: "+opts.Name)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}

	c.permissions.InheritAutoApproval(sessionID, session.ID)

	call, err := c.subAgentCall(subAgent, session.ID, opts.Prompt)
	if err != nil {
		return "", err
	}
	done := c.trackSubSession(session.ID)
	result, err := subAgent.Run(ctx, call)
	done()
	c.askToSignInAgain(err, call.Model)
	if err != nil {
		return "", fmt.Errorf("run sub-agent: %w", err)
	}
	if err := c.updateParentSessionCost(ctx, session.ID, sessionID); err != nil {
		return result.Response.Content.Text(), nil
	}

	return result.Response.Content.Text(), nil
}

// getAllToolNames returns all available tool names.
func (c *coordinator) getAllToolNames(ctx context.Context) []string {
	// Get task agent config for tool list (it has the most tools).
	agentCfg, ok := c.cfg.Config().Agents[config.AgentCoder]
	if !ok {
		return nil
	}
	return agentCfg.AllowedTools
}

// buildSubAgentWithPrompt builds a sub-agent with a custom system prompt.
func (c *coordinator) buildSubAgentWithPrompt(ctx context.Context, systemPrompt string, agent config.Agent) (SessionAgent, error) {
	p, err := c.newPrompt("task", prompt.WithWorkingDir(c.cfg.WorkingDir()))
	if err != nil {
		return nil, err
	}
	var ready errgroup.Group
	result, err := c.buildAgent(ctx, &ready, p, agent, true)
	if err != nil {
		return nil, err
	}
	if err := ready.Wait(); err != nil {
		return nil, err
	}
	all, err := c.buildTools(ctx, agent, true)
	if err != nil {
		return nil, err
	}
	result.SetTools(onlyAllowedTools(all, agent.AllowedTools))
	if systemPrompt != "" {
		result.SetSystemPrompt(systemPrompt)
	}
	return result, nil
}

// buildSubAgentTools builds the tool list for a sub-agent.
func (c *coordinator) buildSubAgentTools(ctx context.Context, agent config.Agent) ([]fantasy.AgentTool, error) {
	return c.buildTools(ctx, agent, true)
}
