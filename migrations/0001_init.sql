-- +goose Up
CREATE TABLE builds (
    id         BIGSERIAL PRIMARY KEY,
    project    TEXT        NOT NULL,
    branch     TEXT        NOT NULL,
    number     INTEGER     NOT NULL CHECK (number > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project, branch, number)
);

CREATE TABLE runs (
    id          BIGSERIAL PRIMARY KEY,
    build_id    BIGINT      NOT NULL REFERENCES builds(id) ON DELETE CASCADE,
    platform    TEXT        NOT NULL,
    config      TEXT        NOT NULL,
    started_at  TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    total       INTEGER     NOT NULL,
    passed      INTEGER     NOT NULL,
    failed      INTEGER     NOT NULL,
    skipped     INTEGER     NOT NULL,
    -- yellow разрешён сразу, чтобы этапу 4 не понадобилась миграция ограничения
    verdict     TEXT        NOT NULL CHECK (verdict IN ('green','yellow','red')),
    UNIQUE (build_id, platform, config)
);

CREATE TABLE tests (
    id      BIGSERIAL PRIMARY KEY,
    project TEXT NOT NULL,
    name    TEXT NOT NULL,
    UNIQUE (project, name)
);

CREATE TABLE test_results (
    id            BIGSERIAL PRIMARY KEY,
    run_id        BIGINT  NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    test_id       BIGINT  NOT NULL REFERENCES tests(id),
    status        TEXT    NOT NULL CHECK (status IN ('passed','failed','skipped')),
    duration_ms   INTEGER CHECK (duration_ms >= 0),
    error_message TEXT,
    UNIQUE (run_id, test_id)
);
-- история теста выбирается по test_id, а UNIQUE (run_id, test_id) здесь не помогает
CREATE INDEX test_results_test_id_idx ON test_results (test_id);

-- +goose Down
DROP TABLE test_results;
DROP TABLE tests;
DROP TABLE runs;
DROP TABLE builds;
