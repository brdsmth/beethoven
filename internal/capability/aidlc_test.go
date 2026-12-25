package capability

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// aidlcStub writes what AI-DLC's own setup does, and refuses what it refuses.
const aidlcStub = `#!/bin/sh -e
if [ -f .claude/CLAUDE.md ]; then echo "keep your version" >&2; exit 4; fi
mkdir -p .claude/skills/aidlc .claude/tools aidlc/spaces/default/memory
echo theirs > .claude/CLAUDE.md
echo tool > .claude/tools/aidlc.ts
echo skill > .claude/skills/aidlc/SKILL.md
echo hooks >> .claude/settings.json
if [ ! -f aidlc/spaces/default/memory/team.md ]; then echo rules > aidlc/spaces/default/memory/team.md; fi
printf '# BEGIN AI-DLC:gitignore\naidlc/active-space\n# END AI-DLC:gitignore\n' >> .gitignore
printf '# BEGIN AI-DLC:gitattributes\n' >> .gitattributes
touch aidlc/active-space
`

func TestAIDLCStaysOutOfGit(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "aidlc"), []byte(aidlcStub), 0o755); err != nil {
		t.Fatal(err)
	}
	c, _ := Get("ai-dlc")
	in := func(dir, script string) string {
		t.Helper()
		cmd := exec.Command("sh", "-e", "-c", script)
		cmd.Dir = filepath.Join(root, dir)
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("in %s: %v\n%s", dir, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %q, want %q", what, got, want)
		}
	}
	const memory = "aidlc/spaces/default/memory/team.md"

	in(".", "git init -q own; git init -q empty")
	in("own", `mkdir .claude; echo mine > .claude/CLAUDE.md; echo mine > .claude/settings.json; echo node_modules > .gitignore
git add -A; git commit -qm init; echo wip > wip.txt`)
	in("own", c.Prepare)
	want("setup commit", in("own", "git show --name-only --format= HEAD"), memory)
	want("status", in("own", "git status --short"), "?? wip.txt")
	want("instructions", in("own", "cat .claude/CLAUDE.md"), "theirs\n\nmine")
	want(".gitignore", in("own", "cat .gitignore"), "node_modules")
	want("what the agent can commit", in("own", `echo x > .claude/new.md; echo dist >> .gitignore; mkdir aidlc/spaces/default/intents
echo r > aidlc/spaces/default/intents/state.md; git add -A; git diff --cached --name-only; git commit -qm work`),
		".claude/new.md\n.gitignore\naidlc/spaces/default/intents/state.md\nwip.txt")

	in(".", "git clone -q own later")
	in("later", c.Prepare)
	want("a later clone's last commit", in("later", "git log -1 --format=%s"), "work")
	want("a later clone's status", in("later", "git status --short"), "")

	in("empty", c.Prepare)
	want("an empty project's files", in("empty", "git ls-files; git status --short"), memory)

	in("own", "git worktree add -q ../unit -b unit")
	want("a unit's worktree", in("unit", "cat .claude/tools/aidlc.ts .claude/settings.json; git status --short"), "tool\nmine\nhooks")
}
