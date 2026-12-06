package postgres_test

import (
	"context"
	"errors"
	"testing"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"poker_bank/internal/domain"
	"poker_bank/internal/interfaces"
	"poker_bank/internal/repository/postgres"
	"poker_bank/internal/repository/postgres/pgtest"
)

// seedSettlements создаёт завершённую игру с переводами (from, to, сумма) между игроками
// players и возвращает id игры и записанные переводы по порядку id.
func seedSettlements(t *testing.T, pool *infrapg.Pool, chatID int64, players []int64, transfers [][3]int64) (int64, []domain.Settlement) {
	t.Helper()
	ctx := context.Background()
	for _, id := range players {
		if err := postgres.NewPlayerRepo(pool).Upsert(ctx, &domain.Player{TelegramUserID: id, DisplayName: "P"}); err != nil {
			t.Fatalf("upsert player: %v", err)
		}
	}
	games := postgres.NewGameRepo(pool)
	gameID, err := games.Create(ctx, &domain.Game{
		ChatID: chatID, DealerTgID: players[0],
		BuyInRub: 1000, BuyInChips: 1000, RebuyRub: 1000, RebuyChips: 1000,
	})
	if err != nil {
		t.Fatalf("create game: %v", err)
	}
	var ss []domain.Settlement
	for _, tr := range transfers {
		ss = append(ss, domain.Settlement{GameID: gameID, FromTgID: tr[0], ToTgID: tr[1], AmountRub: int(tr[2])})
	}
	if err := games.Finish(ctx, interfaces.FinishGameParams{GameID: gameID, Settlements: ss}); err != nil {
		t.Fatalf("finish game: %v", err)
	}
	stored, err := postgres.NewSettlementRepo(pool).ListByGame(ctx, gameID)
	if err != nil || len(stored) != len(transfers) {
		t.Fatalf("list settlements: %v, %+v", err, stored)
	}
	return gameID, stored
}

func TestSettlementMarkOne(t *testing.T) {
	pool := pgtest.Pool(t)
	ctx := context.Background()
	repo := postgres.NewSettlementRepo(pool)

	const (
		chatID   int64 = -4000020
		alice    int64 = 7000000020
		bob      int64 = 7000000021
		carol    int64 = 7000000022
		stranger int64 = 7000000023
	)
	gameID, ss := seedSettlements(t, pool, chatID, []int64{alice, bob, carol, stranger},
		[][3]int64{{alice, bob, 500}, {carol, bob, 300}})
	otherGame, other := seedSettlements(t, pool, chatID, []int64{alice, carol}, [][3]int64{{alice, carol, 100}})
	ab, cb := ss[0].ID, ss[1].ID

	get := func(id int64) domain.Settlement {
		t.Helper()
		list, err := repo.ListByGame(ctx, gameID)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if s.ID == id {
				return s
			}
		}
		t.Fatalf("settlement %d not found", id)
		return domain.Settlement{}
	}
	toggle := func(id, player int64, want domain.SettlementMark) {
		t.Helper()
		got, err := repo.MarkOne(ctx, gameID, id, player, nil)
		if err != nil {
			t.Fatalf("toggle %d by %d: %v", id, player, err)
		}
		if got != want {
			t.Fatalf("toggle %d by %d = %v, want %v", id, player, got, want)
		}
	}

	// Отправитель ставит и снимает «оплатил», время ставится и сбрасывается.
	toggle(ab, alice, domain.SettlementMarked)
	if s := get(ab); !s.IsPaid || s.PaidAt == nil || s.IsReceived {
		t.Fatalf("после оплаты: %+v", s)
	}
	toggle(ab, alice, domain.SettlementUnmarked)
	if s := get(ab); s.IsPaid || s.PaidAt != nil {
		t.Fatalf("после снятия: %+v", s)
	}

	// Получатель — «получил».
	toggle(ab, bob, domain.SettlementMarked)
	if s := get(ab); !s.IsReceived || s.ReceivedAt == nil || s.IsPaid {
		t.Fatalf("после получения: %+v", s)
	}
	toggle(ab, bob, domain.SettlementUnmarked)
	if s := get(ab); s.IsReceived || s.ReceivedAt != nil {
		t.Fatalf("после снятия получения: %+v", s)
	}

	// Явное желаемое состояние: идемпотентно.
	set := func(id, player int64, marked bool, want domain.SettlementMark) {
		t.Helper()
		got, err := repo.MarkOne(ctx, gameID, id, player, &marked)
		if err != nil {
			t.Fatalf("set %d by %d to %v: %v", id, player, marked, err)
		}
		if got != want {
			t.Fatalf("set %d by %d to %v = %v, want %v", id, player, marked, got, want)
		}
	}
	set(ab, alice, false, domain.SettlementAlreadyUnmarked)
	set(ab, alice, true, domain.SettlementMarked)
	paidAt := get(ab).PaidAt
	set(ab, alice, true, domain.SettlementAlreadyMarked)
	if s := get(ab); !s.IsPaid || s.PaidAt == nil || !s.PaidAt.Equal(*paidAt) {
		t.Fatalf("повторная отметка изменила перевод: %+v", s)
	}
	set(ab, alice, false, domain.SettlementUnmarked)
	if s := get(ab); s.IsPaid || s.PaidAt != nil {
		t.Fatalf("после снятия: %+v", s)
	}

	// Перевод, отмеченный обеими сторонами, закрыт: переключить и снять нельзя,
	// marked=true — успех без изменений.
	toggle(ab, alice, domain.SettlementMarked)
	toggle(ab, bob, domain.SettlementMarked)
	toggle(ab, alice, domain.SettlementClosed)
	toggle(ab, bob, domain.SettlementClosed)
	set(ab, alice, false, domain.SettlementClosed)
	set(ab, bob, false, domain.SettlementClosed)
	set(ab, alice, true, domain.SettlementAlreadyMarked)
	set(ab, bob, true, domain.SettlementAlreadyMarked)
	if s := get(ab); !s.IsPaid || !s.IsReceived {
		t.Fatalf("закрытый перевод изменился: %+v", s)
	}

	// Чужой перевод.
	toggle(cb, alice, domain.SettlementNotYours)
	toggle(cb, stranger, domain.SettlementNotYours)
	set(cb, alice, true, domain.SettlementNotYours)
	if s := get(cb); s.IsPaid || s.IsReceived {
		t.Fatalf("чужой перевод изменился: %+v", s)
	}

	// Перевод другой игры и несуществующий id — ErrNoRows.
	for _, id := range []int64{other[0].ID, 1 << 40} {
		if _, err := repo.MarkOne(ctx, gameID, id, alice, nil); !errors.Is(err, infrapg.ErrNoRows) {
			t.Errorf("toggle %d: err = %v, want ErrNoRows", id, err)
		}
	}
	if list, _ := repo.ListByGame(ctx, otherGame); list[0].IsPaid {
		t.Errorf("перевод другой игры изменился: %+v", list[0])
	}
}

// Общая кнопка: отмечает все свои переводы и только ставит отметки.
func TestSettlementMarkByPlayer(t *testing.T) {
	pool := pgtest.Pool(t)
	ctx := context.Background()
	repo := postgres.NewSettlementRepo(pool)

	const (
		chatID int64 = -4000021
		alice  int64 = 7000000030
		bob    int64 = 7000000031
		carol  int64 = 7000000032
	)
	gameID, ss := seedSettlements(t, pool, chatID, []int64{alice, bob, carol},
		[][3]int64{{alice, bob, 500}, {carol, bob, 300}, {alice, carol, 200}})

	changed, err := repo.MarkByPlayer(ctx, gameID, bob)
	if err != nil || changed != 2 {
		t.Fatalf("bob: changed = %d, err = %v", changed, err)
	}
	if changed, err = repo.MarkByPlayer(ctx, gameID, bob); err != nil || changed != 0 {
		t.Fatalf("повтор: changed = %d, err = %v", changed, err)
	}
	// Carol: исходящий 300 → оплачен, входящий 200 → получен.
	if changed, err = repo.MarkByPlayer(ctx, gameID, carol); err != nil || changed != 2 {
		t.Fatalf("carol: changed = %d, err = %v", changed, err)
	}

	list, err := repo.ListByGame(ctx, gameID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64][2]bool{ss[0].ID: {false, true}, ss[1].ID: {true, true}, ss[2].ID: {false, true}}
	for _, s := range list {
		if w := want[s.ID]; s.IsPaid != w[0] || s.IsReceived != w[1] {
			t.Errorf("перевод %d: paid=%v received=%v, want %v", s.ID, s.IsPaid, s.IsReceived, w)
		}
	}
}
