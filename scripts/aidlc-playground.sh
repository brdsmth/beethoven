#!/bin/sh
# A separate Beethoven for trying AI-DLC: its own port, data directory and
# sandbox image, so it shares nothing with the one on port 7070.
set -eu
cd "$(dirname "$0")/.."
image=beethoven-aidlc-sandbox:latest
docker image inspect "$image" >/dev/null 2>&1 || docker build -t "$image" - < internal/sandbox/Dockerfile
[ -f web/dist/index.html ] || (cd web && bun install --frozen-lockfile && bun run build)
go build -o bin/beethoven-aidlc ./cmd/beethoven
unset BEETHOVEN_URL BEETHOVEN_HOSTS BEETHOVEN_GITHUB_APP BEETHOVEN_SLACK_APP MODAL_TOKEN_ID MODAL_TOKEN_SECRET
export BEETHOVEN_ADDR=127.0.0.1:7171 BEETHOVEN_DATA="$HOME/.beethoven-aidlc" BEETHOVEN_IMAGE="$image" BEETHOVEN_SANDBOX=docker
# Never fall back to whoever the gh CLI is signed in as: pass GITHUB_TOKEN to work on repositories.
# The agent is defined in Mastra: run it with "npm run dev" in orchestrator/.
export BEETHOVEN_AGENT_URL="${BEETHOVEN_AGENT_URL-http://127.0.0.1:4111}"
export GITHUB_TOKEN="${GITHUB_TOKEN:-none}"
exec bin/beethoven-aidlc serve
