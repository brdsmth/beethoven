-- What the agent reported having spent in its whole conversation, as JSON, so
-- a turn's cost is what it adds. Claude Code has continued that total when it
-- resumes since 2.1.277 (2026-09-18); before, every turn started from zero.
ALTER TABLE sessions ADD COLUMN agent_spend TEXT NOT NULL DEFAULT '';

UPDATE sessions SET agent_spend = COALESCE((
	SELECT json_object('total', cost_usd) FROM prompts
	WHERE session_id = sessions.id AND cost_usd > 0 AND created_at >= 1789748546000
	ORDER BY created_at DESC, rowid DESC LIMIT 1), '')
WHERE agent_session != '';

-- Until now such totals were recorded as each prompt's cost. Correct the
-- sessions that did, keeping what was recorded: those begun since then whose
-- costs never fall, and whose last cost fits the tokens they used better than
-- the sum of them does. Claude's prices for output, cache reads and cache
-- writes are 5, 0.1 and 2 times that of input.
CREATE TABLE recorded_costs (prompt_id TEXT PRIMARY KEY, session_id TEXT NOT NULL, cost_usd REAL NOT NULL, previous REAL NOT NULL);

WITH turns AS (
	SELECT id, session_id, created_at, cost_usd,
		input_tokens + 5.0*output_tokens + 0.1*cache_read_tokens + 2.0*cache_write_tokens AS weight,
		row_number() OVER w AS n,
		COALESCE(lag(cost_usd) OVER w, 0) AS previous
	FROM prompts WHERE cost_usd > 0
	WINDOW w AS (PARTITION BY session_id ORDER BY created_at, rowid)
), judged AS (
	SELECT session_id, sum(cost_usd) AS summed, max(cost_usd) AS last,
		sum(weight) * sum(CASE WHEN n = 1 THEN cost_usd END) / sum(CASE WHEN n = 1 THEN weight END) AS expected
	FROM turns GROUP BY session_id
	HAVING count(*) > 1 AND min(created_at) >= 1789748546000 AND sum(cost_usd < previous) = 0
)
INSERT INTO recorded_costs
SELECT id, session_id, cost_usd, previous FROM turns
WHERE session_id IN (SELECT session_id FROM judged WHERE abs(last - expected) < abs(summed - expected));

UPDATE prompts SET cost_usd = r.cost_usd - r.previous FROM recorded_costs r WHERE r.prompt_id = prompts.id;
UPDATE sessions SET cost_usd = (SELECT sum(cost_usd) FROM prompts WHERE session_id = sessions.id)
WHERE id IN (SELECT session_id FROM recorded_costs);
ALTER TABLE recorded_costs DROP COLUMN previous;
