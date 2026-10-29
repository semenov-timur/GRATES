-- +goose Up
-- NULL — результат принят до появления анализа истории (этап 4).
ALTER TABLE test_results
    ADD COLUMN classification TEXT
    CHECK (classification IN ('stable','regression','still_failing','fixed','flaky','skipped'));

-- +goose Down
ALTER TABLE test_results DROP COLUMN classification;
