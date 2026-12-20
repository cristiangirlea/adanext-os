-- A compact projection of the final engine result, written with its event.
-- NULL leaves older records available for conservative inline-result reads.
ALTER TABLE attempts ADD COLUMN usage_json TEXT CHECK (usage_json IS NULL OR json_valid(usage_json));
-- Task reads look for an attempt's result event without scanning its other events.
CREATE INDEX events_result ON events(attempt) WHERE kind='result';
