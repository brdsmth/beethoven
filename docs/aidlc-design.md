# Beethoven around AI-DLC

Status: proposed, 2026-12-25. Built on the `aidlc-playground` branch; `main` is unaffected until we switch.

Beethoven organises **work** that moves through stages, instead of chat sessions. AI-DLC decides what
happens next. Beethoven runs it, shows where it is, collects people's answers and approvals, and ships
the result. Small jobs skip all that and run as **quick tasks**, which are today's sessions.

## The two paths

| | Work (default) | Quick task |
|---|---|---|
| For | Features, fixes that need thought, refactors | Typos, small fixes, questions, most automations |
| Runs | An AI-DLC workflow | One prompt, then follow-ups |
| Stops for people | At questions and every approval gate | Only if the agent asks something |
| Leaves behind | Requirements, plans, decisions, audit trail, pull request | A pull request |

- The person chooses when starting; Work is preselected. Beethoven never switches paths by itself.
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
| `needs_answer` | The turn ended with open questions |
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

| | Kept in | In the pull request |
|---|---|---|
| AI-DLC's own files (`.claude/`, 334,000 lines) | Each sandbox, from the pinned capability | No, excluded through `.git/info/exclude` |
| A work's records | Beethoven, saved after each turn | No; the PR description summarises and links to them |
| Rules and lessons (`memory/`) | Beethoven, per project | No |

A work writes only its own record folder, so two works in a project don't collide there. Rule changes are
merged into the project when the work finishes; if the same rule changed meanwhile, a person chooses.

A repository that already has its own AI-DLC setup keeps using it, committed as it is.

## Parallel building

When a plan has several independent units, each gets a child session in its own sandbox and branch, and the
parent merges them. This comes last: until then AI-DLC builds units with subagents in one sandbox.

## Changes elsewhere

- **System prompt**: the short one (built), plus one line for work: put questions and gates in the final message and end the turn.
- **Pull requests**: opened after build and test is approved. Review comments and failing CI still come back as prompts.
- **Insights**: time per stage, time waiting on people, changes requested per stage, cost per work. Answers and approvals
  stop counting as extra cycles. First-try rate stays for quick tasks only.
- **Who may approve**: anyone who can prompt the work today. A "leads approve" option can follow.

## Build order

1. **Requests and status.** Read AI-DLC's files, add `requests`, the new statuses, question forms, approval buttons and
   the stage tracker, on today's sessions. *Done when* a Standard workflow can be finished without typing a number in chat.
2. **Storage.** Exclude AI-DLC's files, save and restore records and rules. *Done when* deleting a sandbox mid-work loses nothing
   but uncommitted code, and the PR holds only the change.
3. **Work first.** `works`, the new home, the workflow picker, turning a quick task into work, Slack buttons, automations, Insights.
4. **Parallel units.**

Each step is usable alone.

## Tested and not

Tested with AI-DLC 2.12.0 in the playground sandbox:

- `/aidlc` runs headless, stops at questions and at a gate, and resumes on the next prompt.
- Answers sent through Beethoven are recorded as a person's (`HUMAN_TURN`, `QUESTION_ANSWERED`).
- With its own files excluded from git, setup leaves 8 files and 392 lines, and its doctor reports no problems.
- Records carry over to a fresh sandbox, through git or as a plain archive.

Not tested yet, and what each could change:

- Approving a gate through Beethoven (step 1).
- Building in unit worktrees, which don't contain the excluded `.claude/` (step 2). If builders need it, link it in.
- Records outside git for a whole workflow: some checks may want them committed (step 2). If so, use a local-only branch.
- Several repositories: AI-DLC expects its records beside them in `/workspace` (step 2).
- Our own Standard scope (step 1). `express` is the fallback.
