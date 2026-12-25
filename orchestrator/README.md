# Orchestrator

The [Mastra](https://mastra.ai) side of Beethoven: the agent's definition, its traces, and the workflows that chain work
together. See [the design](../docs/aidlc-design.md).

## The agent

`src/mastra/agents/beethoven.ts` defines the agent every session runs: its instructions, model and effort. Edit it and the next
turn uses it. A model or effort picked in Beethoven wins over the one here.

The instructions can also be edited in Studio, under **Agents → Beethoven → Editor → System Prompt**. A saved draft changes
nothing; once published, every session's next turn uses it, and later changes to the ones in the code have no effect. The
editor's other tabs, such as Tools, don't reach this agent.

It is Claude Code, running in the session's sandbox and signed in with what is set in Beethoven, a Claude subscription included.
Studio's own chat can't run it, because it has no sandbox: start a session in Beethoven, then find it under **Traces**.

**Logs** has a line for each turn's start and end, linked to its trace, and **Metrics** has tokens, time and errors. All three are
kept in `observability.duckdb`, which only one process can open. If it is ever damaged, Mastra renames it and starts a new one.

In production (`Dockerfile`), Studio is only reachable through Beethoven, at `/mastra`. See
[the setup](../README.md#with-mastra-beside-it).

Saving a file here restarts `npm run dev`, which ends the turns that are running.

## Run

Needs Node 22.18 or later and a running Beethoven (`scripts/aidlc-playground.sh`).

    npm install
    npm run dev

Then open **Traces** in Beethoven, or http://127.0.0.1:4111/mastra, to start a workflow and follow it.

| Variable | Default | For |
|---|---|---|
| `BEETHOVEN_URL` | `http://127.0.0.1:7171` | The Beethoven to use |
| `BEETHOVEN_TOKEN` | none | An API token, if that Beethoven needs one |
| `ANTHROPIC_API_KEY` | none | Triage. Without it every issue becomes AI-DLC work unless you choose a route |
| `TRIAGE_MODEL` | `anthropic/claude-haiku-5-5` | Another triage model; its provider's key is needed instead |
| `ORCHESTRATOR_DATA` | `~/.beethoven-aidlc/orchestrator` | Where paused runs, edited instructions, traces, logs and metrics are kept |

It has no sign-in, so it only listens on this computer.

## Workflows

Steps only call Beethoven's API. Nothing about sandboxes or approvals belongs in them.

**issue**: triage → quick task or AI-DLC work → wait → summary. While people answer and approve in Beethoven the run is
suspended, for days if need be. Every five seconds the watcher resumes the runs whose session is over.

Its prompts are marked as software's (`source: "workflow"`), so AI-DLC won't take them as a person's answer or approval.

A crash in the moment between starting a session and saving that it started leaves a run that never finishes. It isn't
restarted automatically, because that could do the work twice.

## Test

    npm run typecheck && npm test
