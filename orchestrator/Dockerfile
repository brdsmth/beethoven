# Mastra beside a deployed Beethoven. Give it a volume at /data, and an
# ORCHESTRATOR_TOKEN: without one it only listens to its own container.
FROM node:24-slim AS build
WORKDIR /src
ENV MASTRA_TELEMETRY_DISABLED=1
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY tsconfig.json ./
COPY src src
# Claude Code itself runs in Beethoven's sandboxes, never here.
RUN npx mastra build --studio && rm -rf .mastra/output/node_modules/@anthropic-ai/claude-agent-sdk-*

FROM node:24-slim
WORKDIR /app
COPY --from=build /src/.mastra/output ./
ENV NODE_ENV=production MASTRA_TELEMETRY_DISABLED=1 MASTRA_STUDIO_PATH=/app/studio ORCHESTRATOR_DATA=/data
CMD ["node", "index.mjs"]
