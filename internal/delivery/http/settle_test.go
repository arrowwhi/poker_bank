package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"poker_bank/internal/domain"
	"poker_bank/internal/interfaces"
	"poker_bank/internal/repository/postgres"
	"poker_bank/internal/repository/postgres/pgtest"
)

func postAs(t *testing.T, h http.Handler, userID int64, path string) *httptest.ResponseRecorder {
	t.Helper()
	auth := sign(t, url.Values{
		"auth_date": {strconv.FormatInt(time.Now().Unix(), 10)},
		"user":      {`{"id":` + strconv.FormatInt(userID, 10) + `,"username":"player","first_name":"Player"}`},
	})
	r := httptest.NewRequest(http.MethodPost, path, nil)
	r.Header.Set("Authorization", "tma "+auth)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// seedSettledGame — завершённая игра в группе chatID, где все players — известные участники,
// с переводами transfers (from, to, сумма). Возвращает id игры и id переводов по порядку.
func seedSettledGame(t *testing.T, pool *infrapg.Pool, chatID int64, players []int64, transfers [][3]int64) (int64, []int64) {
	t.Helper()
	ctx := context.Background()
	for _, id := range players {
		if err := postgres.NewPlayerRepo(pool).Upsert(ctx, &domain.Player{TelegramUserID: id, DisplayName: "P"}); err != nil {
			t.Fatalf("upsert player: %v", err)
		}
		if err := postgres.NewChatRepo(pool).TouchMember(ctx, chatID, id); err != nil {
			t.Fatalf("touch member: %v", err)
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
	if err != nil {
		t.Fatalf("list settlements: %v", err)
	}
	ids := make([]int64, len(stored))
	for i, s := range stored {
		ids[i] = s.ID
	}
	return gameID, ids
}

type settleResp struct {
	Settlements []struct {
		ID         int64 `json:"id"`
		IsPaid     bool  `json:"is_paid"`
		IsReceived bool  `json:"is_received"`
	} `json:"settlements"`
	Error *struct {
		Code string `json:"code"`
	} `json:"error"`
}

func decodeSettle(t *testing.T, w *httptest.ResponseRecorder) settleResp {
	t.Helper()
	var out settleResp
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", w.Body.String(), err)
	}
	return out
}

// POST /api/games/{id}/settlements/{sid}/mark — отметка и отмена своего флага на одном
// переводе; ошибки на чужом, закрытом, несуществующем переводе и в незавершённой игре.
func TestToggleSettlementEndpoint(t *testing.T) {
	pool := pgtest.Pool(t)
	h := apiOnPool(pool)

	const (
		chatID   int64 = -4000030
		alice    int64 = 7000000040
		bob      int64 = 7000000041
		carol    int64 = 7000000042
		stranger int64 = 7000000043
	)
	gameID, ids := seedSettledGame(t, pool, chatID, []int64{alice, bob, carol, stranger},
		[][3]int64{{alice, bob, 500}, {carol, bob, 300}})
	mark := func(user, sid int64) *httptest.ResponseRecorder {
		return postAs(t, h, user, fmt.Sprintf("/api/games/%d/settlements/%d/mark", gameID, sid))
	}
	expect := func(w *httptest.ResponseRecorder, status int, code string) settleResp {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status = %d, want %d, body = %s", w.Code, status, w.Body.String())
		}
		out := decodeSettle(t, w)
		if code != "" && (out.Error == nil || out.Error.Code != code) {
			t.Fatalf("error = %+v, want %s", out.Error, code)
		}
		return out
	}

	// Отметка отправителем — в ответе полное состояние игры.
	out := expect(mark(alice, ids[0]), http.StatusOK, "")
	if len(out.Settlements) != 2 || !out.Settlements[0].IsPaid || out.Settlements[0].IsReceived || out.Settlements[1].IsPaid {
		t.Fatalf("после отметки: %+v", out.Settlements)
	}
	// Повторное нажатие снимает отметку.
	out = expect(mark(alice, ids[0]), http.StatusOK, "")
	if out.Settlements[0].IsPaid {
		t.Fatalf("после отмены: %+v", out.Settlements)
	}

	expect(mark(alice, ids[1]), http.StatusForbidden, "not_your_settlement")
	expect(mark(alice, 1<<40), http.StatusNotFound, "settlement_not_found")

	// Обе стороны отметили — перевод закрыт.
	expect(mark(alice, ids[0]), http.StatusOK, "")
	out = expect(mark(bob, ids[0]), http.StatusOK, "")
	if !out.Settlements[0].IsPaid || !out.Settlements[0].IsReceived {
		t.Fatalf("перевод не закрыт: %+v", out.Settlements)
	}
	expect(mark(bob, ids[0]), http.StatusConflict, "settlement_closed")
	expect(mark(alice, ids[0]), http.StatusConflict, "settlement_closed")

	// Перевод другой игры по пути этой игры не находится.
	_, otherIDs := seedSettledGame(t, pool, chatID, []int64{alice, carol}, [][3]int64{{alice, carol, 100}})
	expect(mark(alice, otherIDs[0]), http.StatusNotFound, "settlement_not_found")

	// Общая кнопка: коды прежние.
	settle := func(user int64) *httptest.ResponseRecorder {
		return postAs(t, h, user, fmt.Sprintf("/api/games/%d/settle", gameID))
	}
	out = expect(settle(carol), http.StatusOK, "")
	if !out.Settlements[1].IsPaid {
		t.Fatalf("общая кнопка не отметила: %+v", out.Settlements)
	}
	expect(settle(carol), http.StatusConflict, "already_marked")
	expect(settle(stranger), http.StatusConflict, "not_in_settlements")

	// Незавершённая игра.
	active, err := postgres.NewGameRepo(pool).Create(context.Background(), &domain.Game{
		ChatID: chatID - 1, DealerTgID: alice,
		BuyInRub: 1000, BuyInChips: 1000, RebuyRub: 1000, RebuyChips: 1000,
	})
	if err != nil {
		t.Fatalf("create active game: %v", err)
	}
	expect(postAs(t, h, alice, fmt.Sprintf("/api/games/%d/settlements/%d/mark", active, ids[0])), http.StatusConflict, "not_finished")
	expect(postAs(t, h, alice, fmt.Sprintf("/api/games/%d/settle", active)), http.StatusConflict, "not_finished")
}
