-- +goose Up

-- Напоминания о незакрытых переводах: когда было последнее и сколько их уже отправлено.
ALTER TABLE games ADD COLUMN IF NOT EXISTS settle_reminded_at TIMESTAMPTZ;
ALTER TABLE games ADD COLUMN IF NOT EXISTS settle_reminder_count INTEGER NOT NULL DEFAULT 0;

-- Джоб напоминаний берёт только завершённые игры внутри окна напоминаний
-- (ended_at > now() - (max+1) × интервал) — по этому индексу.
CREATE INDEX IF NOT EXISTS games_finished_ended_at ON games (ended_at) WHERE status = 'finished';

-- +goose Down

DROP INDEX IF EXISTS games_finished_ended_at;
ALTER TABLE games DROP COLUMN IF EXISTS settle_reminder_count;
ALTER TABLE games DROP COLUMN IF EXISTS settle_reminded_at;
