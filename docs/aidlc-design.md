# Beethoven around AI-DLC

Status: in progress, 2026-12-25. Requests, statuses, the agent in Mastra and a first workflow are built. Built on the `aidlc-playground` branch; `main` is unaffected until we switch.

Beethoven organises **work** that moves through stages, instead of chat sessions. AI-DLC decides what
happens next. Beethoven runs it, shows where it is, collects people's answers and approvals, and ships
the result. Small jobs skip all that and run as **quick tasks**, which are today's sessions.

## Layers

| Layer | Does | Where |
|---|---|---|
| Beethoven | Where people work: requests, questions, approvals, documents, pull requests. Owns sandboxes, secrets and history | This server |
| Mastra | Defines the agent, drives every turn, records traces, and chains work together | `orchestrator/` |
| AI-DLC | The lifecycle inside one piece of work | The `ai-dlc` capability |
| Claude Code | The agent itself, unmodified, in the session's sandbox | The sandbox image |

- **The agent is defined in Mastra** (`orchestrator/src/mastra/agents/beethoven.ts`): instructions, model, effort. Beethoven adds
  only what depends on the session: where it works and the person's own instructions and choices.
- **How a turn runs**: Beethoven asks Mastra for it with a one-time key. Mastra's agent starts Claude Code with that key, and
  Beethoven runs it in the sandbox, passing input and output through and reading the output for its own log.
- **Mastra never gets the sign-in, secrets or tool tokens.** Beethoven adds them to the process. Traces do hold what the agent
  read and ran, with values that look like credentials filtered out.
- **Sign-in**: Claude Code signs in with the person's own Claude subscription or API key. Calling the model from Mastra directly would
  need an API key. Anthropic doesn't let a product collect or route other people's subscription sign-ins, so a hosted
  Beethoven needs API keys, or each person signing in to Claude Code through Anthropic's own flow.
- **Mastra is required** when `BEETHOVEN_AGENT_URL` is set. A turn waits 20 seconds for it, then fails saying so. Without the setting
  Beethoven runs the agent itself, from its own copy of the instructions; that path goes when we switch.
- AI-DLC's stages are never copied into Mastra workflows: two trackers of the same gates could disagree.
- Software marks its prompts `source: "workflow"`. AI-DLC then refuses them as answers or approvals. This is a label, not
  a lock: whoever holds a person's API token can leave it out. Service tokens that can only be software come before any hosted use.
- Beethoven gets no new "when this finishes, start that" logic. Its automations stay for one event starting one job.

## The two paths

| | Work (default) | Quick task |
|---|---|---|
| For | Features, fixes that need thought, refactors | Typos, small fixes, questions, most automations |
| Runs | An AI-DLC workflow | One prompt, then follow-ups |
| Stops for people | At questions and every approval gate | Only if the agent asks something |
| Leaves behind | Requirements, plans, decisions, audit trail, pull request | A pull request |

- The person chooses in New session (built); Work is preselected. The API takes `mode: work | quick`, and work brings the
  AI-DLC capability with it. It needs a single repository, or none.
- AI-DLC first proposes a plan and waits for the person to agree it; the session says it needs an answer (built).
- Beethoven never switches paths by itself.
- A quick task that grows can be **turned into work**: its conversation becomes the new work's request.
- Automations start quick tasks unless set to start work. Work they start runs to the first gate and waits.

## Workflows offered

| Name | AI-DLC scope | Notes |
|---|---|---|
| **Standard** (default) | our own | Requirements, code, build and test, then a pull request |
| Bug fix | `bugfix` | Adds reverse engineering of the existing code |
| Planned | `classic` | Requirements to build and test, with design and units |
| Full | `feature` | Every stage |

`express` is not the default because it goes on into deployment stages, which a sandbox without cloud
credentials can't carry out. AI-DLC supports saved custom scopes, so Standard is configuration, not a fork.

## What people see

**Home** lists work by what it needs, in this order: *Needs you*, *Running*, *Finished*. Quick tasks sit
in the same lists with a small mark.

**A piece of work** has three parts:

1. A stage tracker: done, current, still to come, skipped.
2. The current request, if there is one: a question form, or a document with **Approve** and **Request changes**.
3. The conversation, collapsed by default.

**Slack** posts each request in the thread with buttons for approvals. Free-text replies keep working.

## Status

| Status | When |
|---|---|
| `running` | A prompt is running or queued |
| `needs_answer` | The turn ended with open questions, or AI-DLC stopped without saying why |
| `needs_approval` | The current stage is `[?]` in AI-DLC's state file |
| `done`, `failed`, `stopped` | As today; work is `done` only when its workflow completes |

If AI-DLC stops between stages with none of these, work shows `needs_answer` with the agent's last
message. It must never look finished when it isn't.

## Data

- `works`: title, request, project, team, owner, workflow, AI-DLC's id for it, phase, stage, status.
- `work_stages`: one row per stage and attempt: state, started, finished.
- `requests`: what we ask people. Kind (question or approval), stage, the prompt that raised it, a **list** of
  questions each with its options and suggested role, the documents to review, then the answers, who gave them and when.
- `sessions` gain `work_id`. A session stays what runs in one sandbox; work can have several.

Quick tasks use `requests` too, through an `ask_person` tool, so both paths have one way of asking.

## How Beethoven follows AI-DLC

After each turn, before the sandbox can stop, the server reads from it:

| File | For |
|---|---|
| `intents/intents.json` | Which work exists, its workflow and whether it's in flight |
| `<record>/aidlc-state.md` | Stage boxes: `[ ]` `[-]` `[?]` `[R]` `[x]` `[S]` |
| `<record>/**/*-questions.md` | Questions, options and empty `[Answer]:` lines |
| `<record>/audit/*.md` | Times, and who answered |

Rules:

- **Read, never write.** Answers and approvals go in as the person's ordinary prompt, because AI-DLC counts a
  submitted prompt as proof that a person is there. Its engine commands are documented as "not for human scripts".
- **Answer in words, not numbers.** The file letters its options and the chat numbers them, so the form sends the option's text.
- **Prompts nobody wrote** set `AIDLC_UNATTENDED=1` (built), so they can't pass a gate.
- **Pin the version** and test the parser against recorded files from it. If a file can't be read, show the
  conversation and a warning instead of guessing.

## Where files live

Today, and where it is going (step 3):

| | Today (built) | Step 3 |
|---|---|---|
| AI-DLC's own files (`.claude/`, 334,000 lines) | Each sandbox, from the pinned capability; excluded through `.git/info/exclude` | The same |
| A work's records | Committed with the work, in `aidlc/` | Beethoven, saved after each turn; the PR description summarises and links to them |
| Rules and lessons (`memory/`) | Committed: 8 files, 392 lines at first | Beethoven, per project |

Where a project has its own `.claude/CLAUDE.md` or `.claude/settings.json`, the sandbox's copy has AI-DLC's part added and git is
told to ignore the difference. Worktrees get their own copy of `.claude/` through a `post-checkout` hook.

A work writes only its own record folder, so two works in a project don't collide there. Rule changes are
merged into the project when the work finishes; if the same rule changed meanwhile, a person chooses.

A repository that already has its own AI-DLC setup keeps using it, committed as it is.

## Parallel building

When a plan has several independent units, a Mastra workflow starts a session for each, in its own sandbox and branch,
and waits for all of them. How their branches are merged is still to be designed. This comes last: until then AI-DLC builds units with subagents in one sandbox.

## Changes elsewhere

- **System prompt**: the short one, now in Mastra (built), plus one line for work: put questions and gates in the final message and end the turn.
- **Pull requests**: opened after build and test is approved. Review comments and failing CI still come back as prompts.
- **Insights**: time per stage, time waiting on people, changes requested per stage, cost per work. Answers and approvals
  stop counting as extra cycles. First-try rate stays for quick tasks only.
- **Who may approve**: anyone who can prompt the work today. A "leads approve" option can follow.

## Build order

1. **Requests and status (built).** Read AI-DLC's files, the new statuses, question forms, approval buttons and
   the stage tracker, on today's sessions. *Done when* a Standard workflow can be finished without typing a number in chat.
   What is asked is kept on the session (`work`); a `requests` table with who answered and when comes with step 4.
2. **First Mastra workflow (built).** Issue → triage → quick task or work → summary, started by hand. *Still to do*: start it from
   a GitHub issue, post the summary to Slack.
3. **Storage.** Exclude AI-DLC's files (built), save and restore records and rules. *Done when* deleting a sandbox mid-work loses nothing
   but uncommitted code, and the PR holds only the change.
4. **Work first.** `works`, the new home, the workflow picker, turning a quick task into work, Slack buttons, automations, Insights.
5. **Parallel units**, on Mastra.

Each step is usable alone.

## Tested and not

Tested with AI-DLC 2.12.0 in the playground sandbox:

- `/aidlc` runs headless, stops at questions and at a gate, and resumes on the next prompt.
- Answers sent through Beethoven are recorded as a person's (`HUMAN_TURN`, `QUESTION_ANSWERED`).
- Questions answered and a stage approved with the web buttons; both recorded by AI-DLC as a person's.
- An approval sent by software was refused and the gate stayed open.
- A Mastra run waited through questions, two gates and a restart of Mastra, then finished.
- A person took an express workflow from request to finished in Beethoven.
- The agent defined in Mastra ran sessions, follow-ups, a stop and an AI-DLC start in the sandbox, on a Claude subscription, with a trace of each turn.
- With its own files excluded from git, setup leaves 8 files and 392 lines, and its doctor reports no problems.
- Records carry over to a fresh sandbox, through git or as a plain archive.

Not tested yet, and what each could change:

- The Mastra agent on Modal sandboxes; only Docker was tried.
- Triage by a model (no key was set).
- Building units in worktrees from start to finish. A new worktree gets AI-DLC's files and its doctor passes there, unless the
  project keeps its git hooks in its own files (`core.hooksPath`).
- Records outside git for a whole workflow: some checks may want them committed (step 3). If so, use a local-only branch.
- Several repositories: AI-DLC expects its records beside them in `/workspace` (step 3).
- Our own Standard scope (step 4). `express` is the fallback.
