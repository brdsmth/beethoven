-- Where a session's AI-DLC work is, as JSON; '' = it isn't doing any.
ALTER TABLE sessions ADD COLUMN work TEXT NOT NULL DEFAULT '';
