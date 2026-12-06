package service

import (
	"context"
	"errors"
	"testing"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"poker_bank/internal/domain"
	"poker_bank/internal/interfaces"
)

// memSettleRows — переводы в памяти с той же логикой отметок, что у SettlementRepo.
type memSettleRows struct {
	interfaces.SettlementRepository
	rows []domain.Settlement
}

func (m *memSettleRows) ListByGame(_ context.Context, gameID int64) ([]domain.Settlement, error) {
	var out []domain.Settlement
	for _, s := range m.rows {
		if s.GameID == gameID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memSettleRows) MarkByPlayer(_ context.Context, gameID, tgID int64) (int64, error) {
	var changed int64
	for i := range m.rows {
		s := &m.rows[i]
		if s.GameID != gameID {
			continue
		}
		if s.FromTgID == tgID && !s.IsPaid {
			s.IsPaid = true
			changed++
		}
		if s.ToTgID == tgID && !s.IsReceived {
			s.IsReceived = true
			changed++
		}
	}
	return changed, nil
}

func (m *memSettleRows) MarkOne(_ context.Context, gameID, id, tgID int64, want *bool) (domain.SettlementMark, error) {
	for i := range m.rows {
		s := &m.rows[i]
		if s.ID != id || s.GameID != gameID {
			continue
		}
		if s.FromTgID != tgID && s.ToTgID != tgID {
			return domain.SettlementNotYours, nil
		}
		flag := &s.IsReceived
		if s.FromTgID == tgID {
			flag = &s.IsPaid
		}
		switch {
		case want != nil && *want == *flag && *flag:
			return domain.SettlementAlreadyMarked, nil
		case want != nil && *want == *flag:
			return domain.SettlementAlreadyUnmarked, nil
		case s.Closed():
			return domain.SettlementClosed, nil
		}
		*flag = !*flag
		if *flag {
			return domain.SettlementMarked, nil
		}
		return domain.SettlementUnmarked, nil
	}
	return 0, infrapg.ErrNoRows
}

const (
	settleGame int64 = 3
	alice      int64 = 1
	bob        int64 = 2
	carol      int64 = 3
	stranger   int64 = 9
)

func newSettleService() (*GameService, *memSettleRows) {
	repo := &memSettleRows{rows: []domain.Settlement{
		{ID: 11, GameID: settleGame, FromTgID: alice, ToTgID: bob, AmountRub: 500},
		{ID: 12, GameID: settleGame, FromTgID: carol, ToTgID: bob, AmountRub: 300},
		{ID: 21, GameID: 4, FromTgID: alice, ToTgID: carol, AmountRub: 100},
	}}
	return NewGameService(nil, nil, nil, nil, repo, nil, nil, nil, nil), repo
}

func finishedGame(id int64) *domain.Game {
	return &domain.Game{ID: id, Status: domain.GameStatusFinished}
}

func TestSetSettlementMark(t *testing.T) {
	ctx := context.Background()
	s, repo := newSettleService()
	g := finishedGame(settleGame)
	yes, no := true, false

	steps := []struct {
		name            string
		id, player      int64
		want            *bool
		marked, changed bool
		err             error
	}{
		{"отправитель отмечает", 11, alice, nil, true, true, nil},
		{"отправитель снимает", 11, alice, nil, false, true, nil},
		{"снять неотмеченный — без изменений", 11, alice, &no, false, false, nil},
		{"явная отметка", 11, alice, &yes, true, true, nil},
		{"повторная явная отметка — без изменений", 11, alice, &yes, true, false, nil},
		{"получатель отмечает — перевод закрыт", 11, bob, nil, true, true, nil},
		{"закрытый не переключается получателем", 11, bob, nil, false, false, ErrSettlementClosed},
		{"закрытый не переключается отправителем", 11, alice, nil, false, false, ErrSettlementClosed},
		{"закрытый не снимается явно", 11, alice, &no, false, false, ErrSettlementClosed},
		{"явная отметка закрытого — без изменений", 11, bob, &yes, true, false, nil},
		{"чужой перевод", 12, alice, nil, false, false, ErrNotYourSettlement},
		{"чужой перевод явно", 12, alice, &yes, false, false, ErrNotYourSettlement},
		{"посторонний", 12, stranger, nil, false, false, ErrNotYourSettlement},
		{"перевод другой игры", 21, alice, nil, false, false, ErrSettlementNotFound},
		{"несуществующий перевод", 999, alice, &yes, false, false, ErrSettlementNotFound},
	}
	for _, st := range steps {
		marked, changed, err := s.SetSettlementMark(ctx, g, st.id, st.player, st.want)
		if !errors.Is(err, st.err) || (st.err == nil && err != nil) {
			t.Fatalf("%s: err = %v, want %v", st.name, err, st.err)
		}
		if marked != st.marked || changed != st.changed {
			t.Fatalf("%s: marked, changed = %v, %v, want %v, %v", st.name, marked, changed, st.marked, st.changed)
		}
	}
	if r := repo.rows[0]; !r.IsPaid || !r.IsReceived {
		t.Errorf("перевод 11 должен быть закрыт: %+v", r)
	}
	if r := repo.rows[1]; r.IsPaid || r.IsReceived {
		t.Errorf("перевод 12 не должен меняться: %+v", r)
	}

	active := &domain.Game{ID: settleGame, Status: domain.GameStatusActive}
	if _, _, err := s.SetSettlementMark(ctx, active, 12, carol, &yes); !errors.Is(err, ErrGameNotFinished) {
		t.Errorf("активная игра: err = %v, want ErrGameNotFinished", err)
	}
}

func TestMarkSettlementsByPlayer(t *testing.T) {
	ctx := context.Background()
	s, repo := newSettleService()
	g := finishedGame(settleGame)

	if err := s.MarkSettlementsByPlayer(ctx, &domain.Game{ID: settleGame, Status: domain.GameStatusCancelled}, bob); !errors.Is(err, ErrGameNotFinished) {
		t.Fatalf("отменённая игра: err = %v", err)
	}
	if err := s.MarkSettlementsByPlayer(ctx, g, bob); err != nil {
		t.Fatalf("первая отметка: %v", err)
	}
	if !repo.rows[0].IsReceived || !repo.rows[1].IsReceived || repo.rows[0].IsPaid {
		t.Fatalf("получатель отмечает только входящие: %+v", repo.rows)
	}
	if err := s.MarkSettlementsByPlayer(ctx, g, bob); !errors.Is(err, ErrAlreadyMarked) {
		t.Fatalf("повтор: err = %v, want ErrAlreadyMarked", err)
	}
	if err := s.MarkSettlementsByPlayer(ctx, g, stranger); !errors.Is(err, ErrNotInSettlements) {
		t.Fatalf("посторонний: err = %v, want ErrNotInSettlements", err)
	}

	// Общая кнопка ничего не снимает: снятая через кнопку перевода отметка ставится обратно.
	if _, _, err := s.SetSettlementMark(ctx, g, 12, bob, nil); err != nil {
		t.Fatalf("снятие: %v", err)
	}
	if err := s.MarkSettlementsByPlayer(ctx, g, bob); err != nil || !repo.rows[1].IsReceived {
		t.Fatalf("повторная общая отметка: err = %v, rows = %+v", err, repo.rows)
	}
}
