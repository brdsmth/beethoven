package session_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/brdsmth/beethoven/internal/fake"
	"github.com/brdsmth/beethoven/internal/session"
	"github.com/brdsmth/beethoven/internal/store"
)

func TestModeOfANewSession(t *testing.T) {
	for _, c := range []struct {
		name, mode, prompt, want string
		settings                 []string
		events                   int
	}{
		{"work", session.ModeWork, "Add export\n\nAs CSV.", "/aidlc Add export\n\nAs CSV.", nil, 1},
		{"work already set up", session.ModeWork, "Add export", "/aidlc Add export", []string{"ai-dlc"}, 0},
		{"work with the command typed", session.ModeWork, "/aidlc express Add export", "/aidlc express Add export", nil, 1},
		{"quick", session.ModeQuick, "Fix a typo", "Fix a typo", nil, 0},
		{"unsaid", "", "Fix a typo", "Fix a typo", nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := fake.NewEnv(t)
			if err := env.DB.SaveSettings(ctx, store.Settings{Overrides: store.Overrides{Capabilities: c.settings}}); err != nil {
				t.Fatal(err)
			}
			s, p, err := env.M.Submit(ctx, session.Request{Prompt: c.prompt, Mode: c.mode, Author: jane, Source: "test"})
			if err != nil {
				t.Fatal(err)
			}
			waitStatus(t, env, p.ID, store.Done)
			if p.Content != c.want {
				t.Errorf("prompt = %q, want %q", p.Content, c.want)
			}
			if c.name == "work" && s.Title != "Add export" {
				t.Errorf("title = %q", s.Title)
			}
			if evs := capabilityEvents(t, env, s.ID, session.EvCapability); len(evs) != c.events {
				t.Errorf("%d capabilities added, want %d", len(evs), c.events)
			}
			have, err := env.M.Capabilities(ctx, s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(have.Enabled, "ai-dlc"); got != (c.mode == session.ModeWork) {
				t.Errorf("AI-DLC enabled = %v", got)
			}
		})
	}
}

func TestModeIsChecked(t *testing.T) {
	env := fake.NewEnv(t)
	for name, r := range map[string]session.Request{
		"unknown":  {Prompt: "x", Mode: "slow"},
		"no words": {Mode: session.ModeWork, Attachments: []store.Attachment{{Name: "a.txt", Data: []byte("a")}}},
		"several repositories": {Prompt: "x", Mode: session.ModeWork,
			Repos: []store.RepoRef{{Repo: "o/a"}, {Repo: "o/b"}}},
	} {
		if _, _, err := env.M.Submit(ctx, r); !errors.Is(err, session.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if all, _ := env.DB.Sessions(ctx, store.SessionFilter{}); len(all) != 0 {
		t.Errorf("left %d sessions behind", len(all))
	}
}
