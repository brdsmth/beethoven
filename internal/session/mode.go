package session

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/brdsmth/beethoven/internal/capability"
	"github.com/brdsmth/beethoven/internal/store"
)

// How a new session goes about its prompt.
const (
	ModeWork  = "work"  // through an AI-DLC workflow, with its questions and approvals
	ModeQuick = "quick" // straight away
)

const (
	aidlcCapability = "ai-dlc"
	aidlcCommand    = "/aidlc"
)

func validateMode(r Request) error {
	switch r.Mode {
	case "", ModeQuick:
		return nil
	case ModeWork:
		if strings.TrimSpace(r.Prompt) == "" {
			return fmt.Errorf("%w: say what to build", ErrInvalid)
		}
		return nil
	}
	return fmt.Errorf("%w: mode must be work or quick", ErrInvalid)
}

// workPrompt starts an AI-DLC workflow for a request, unless it does already.
func workPrompt(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	if strings.Fields(prompt)[0] == aidlcCommand {
		return prompt
	}
	return aidlcCommand + " " + prompt
}

// setUpWork has a new session's sandbox come with AI-DLC, where the settings
// don't already.
func (m *Manager) setUpWork(ctx context.Context, s store.Session) error {
	eff, err := m.Effective(ctx, s.EnvironmentID)
	if err != nil || slices.Contains(eff.Capabilities, aidlcCapability) {
		return err
	}
	r, err := m.runner(ctx, s.ID)
	if err != nil {
		return err
	}
	c, _ := capability.Get(aidlcCapability)
	r.emit("", EvCapability, map[string]any{"id": c.ID, "name": c.Name, "by": "web", "kept": "session"})
	return nil
}
