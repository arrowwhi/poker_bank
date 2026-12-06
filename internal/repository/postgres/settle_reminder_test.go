package postgres_test

import (
	"context"
	"testing"
	"time"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"poker_bank/internal/domain"
	"poker_bank/internal/repository/postgres"
	"poker_bank/internal/repository/postgres/pgtest"
)

// Напоминания о переводах: игра отбирается, только когда она завершена давнее интервала
// (или прошлого напоминания), у неё есть открытые переводы и сообщение с планом, и не
// больше maxCount раз.
func TestClaimSettleReminders(t *testing.T) {
	pool := pgtest.Pool(t)
	ctx := context.Background()

	const (
		chatID   int64 = -4000020
		debtor   int64 = 7000000020
		creditor int64 = 7000000021
		interval       = 48 * time.Hour
		maxCount       = 2
	)

	if err := postgres.NewPlayerRepo(pool).Upsert(ctx, &domain.Player{TelegramUserID: creditor, Username: "creditor"}); err != nil {
		t.Fatalf("upsert creditor: %v", err)
	}
	games := postgres.NewGameRepo(pool)

	// seed — завершённая игра с одним переводом; endedAgo сдвигает ended_at в прошлое,
	// msgID = 0 — без сообщения с планом.
	seed := func(endedAgo time.Duration, paid, received bool, msgID int64) int64 {
		t.Helper()
		id := pgtest.SeedFinishedGame(t, pool, chatID, debtor, -500)
		exec(t, pool, `INSERT INTO settlements (game_id, from_tg_id, to_tg_id, amount_rub, is_paid, is_received)
			VALUES ($1, $2, $3, 500, $4, $5)`, id, debtor, creditor, paid, received)
		exec(t, pool, `UPDATE games SET ended_at = now() - $2 * interval '1 second' WHERE id = $1`, id, endedAgo.Seconds())
		if msgID != 0 {
			if err := games.SetSettleMessageID(ctx, id, msgID); err != nil {
				t.Fatalf("set settle message id: %v", err)
			}
		}
		return id
	}

	seed(time.Hour, false, false, 11)          // завершена недавно
	seed(72*time.Hour, true, true, 12)         // все переводы закрыты
	seed(72*time.Hour, false, false, 0)        // нет сообщения с планом
	due := seed(72*time.Hour, true, false, 14) // оплачено, но получение не подтверждено
	// Окно напоминаний — (maxCount+1)×interval = 144ч: игра давнее окна не напоминается
	// вовсе (count=0, переводы открыты — как у старых игр после деплоя), внутри окна — да.
	seed(7*24*time.Hour, false, false, 15)
	edge := seed(140*time.Hour, false, false, 16)

	claim := func() []domain.SettleReminder {
		t.Helper()
		got, err := games.ClaimSettleReminders(ctx, interval, maxCount)
		if err != nil {
			t.Fatalf("claim: %v", err)
		}
		return got
	}

	got := claim()
	want := domain.SettleReminder{GameID: due, ChatID: chatID, SettleMessageID: 14}
	wantEdge := domain.SettleReminder{GameID: edge, ChatID: chatID, SettleMessageID: 16}
	if len(got) != 2 || !containsReminder(got, want) || !containsReminder(got, wantEdge) {
		t.Fatalf("первое напоминание: got %+v, want [%+v %+v]", got, want, wantEdge)
	}

	// Сразу после напоминания игра не отбирается: интервал считается от него.
	if got = claim(); len(got) != 0 {
		t.Fatalf("сразу после напоминания: got %+v, want empty", got)
	}

	exec(t, pool, `UPDATE games SET settle_reminded_at = now() - interval '49 hours' WHERE id = $1`, due)
	if got = claim(); len(got) != 1 || got[0] != want {
		t.Fatalf("второе напоминание: got %+v, want [%+v]", got, want)
	}

	// После maxCount напоминаний — больше никогда.
	exec(t, pool, `UPDATE games SET settle_reminded_at = now() - interval '30 days' WHERE id = $1`, due)
	if got = claim(); len(got) != 0 {
		t.Fatalf("после %d напоминаний: got %+v, want empty", maxCount, got)
	}
}

func containsReminder(list []domain.SettleReminder, r domain.SettleReminder) bool {
	for _, x := range list {
		if x == r {
			return true
		}
	}
	return false
}

func exec(t *testing.T, pool *infrapg.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}
