package telegram

import (
	"context"
	"fmt"
	"strings"
	"testing"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"poker_bank/internal/domain"
	"poker_bank/internal/interfaces"
	"poker_bank/internal/pkg/tgforum"
	"poker_bank/internal/service"
)

func settlePlayers() mapPlayers {
	return mapPlayers{
		1: {TelegramUserID: 1, DisplayName: "Евгений"},
		2: {TelegramUserID: 2, Username: "zakhaarovv"},
		3: {TelegramUserID: 3, DisplayName: "Очень Длинное Имя Игрока"},
		4: {TelegramUserID: 4, DisplayName: "Аномально Длинное Имя Игрока Без Username Вообще"},
	}
}

// settleHandler — обработчик с игроками settlePlayers; app — настроена ли ссылка на Mini App.
func settleHandler(app bool) *Handler {
	h := NewHandler(tgforum.NewTracker(), nil, service.NewPlayerService(settlePlayers()), nil, nil, noTopics{})
	if app {
		h.SetWebAppShortName("app")
		h.botUsername = func() string { return "bot" }
	}
	return h
}

func callbacks(m *Markup) []string {
	if m == nil {
		return nil
	}
	var out []string
	for _, row := range m.InlineKeyboard {
		for _, b := range row {
			if b.CallbackData != "" {
				out = append(out, b.CallbackData)
			} else {
				out = append(out, "url:"+b.URL)
			}
		}
	}
	return out
}

// План — список «•» без номеров, 🟢 стоит перед отметившимся.
func TestEndGameMessageList(t *testing.T) {
	h := settleHandler(false)
	text := h.buildEndGameMessage(context.Background(), 7, 0, []domain.Settlement{
		{ID: 11, FromTgID: 1, ToTgID: 2, AmountRub: 500, IsPaid: true},
		{ID: 12, FromTgID: 3, ToTgID: 2, AmountRub: 300, IsReceived: true},
	})
	for _, want := range []string{
		"• 🟢" + linkEvgeny + " → @zakhaarovv: 500₽\n",
		`• <a href="tg://user?id=3">Очень Длинное Имя Игрока</a> → 🟢@zakhaarovv: 300₽` + "\n",
		"повторное нажатие снимает отметку",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("текст %q не содержит %q", text, want)
		}
	}
	if strings.Contains(text, "Все расчёты закрыты") {
		t.Errorf("расчёты ещё не закрыты: %q", text)
	}

	closed := h.buildEndGameMessage(context.Background(), 7, 0, []domain.Settlement{
		{ID: 11, FromTgID: 1, ToTgID: 2, AmountRub: 500, IsPaid: true, IsReceived: true},
	})
	if !strings.Contains(closed, "✅ Все расчёты закрыты.") || strings.Contains(closed, "повторное нажатие") {
		t.Errorf("всё закрыто: %q", closed)
	}
}

// По кнопке в строке на каждый незакрытый перевод с полными именами и 🟢, закрытый перевод
// кнопки не получает, ниже — общая кнопка и ссылка на приложение.
func TestSettleMarkupButtons(t *testing.T) {
	h := settleHandler(true)
	m := h.settleMarkup(context.Background(), 7, []domain.Settlement{
		{ID: 11, FromTgID: 1, ToTgID: 2, AmountRub: 500, IsPaid: true},
		{ID: 12, FromTgID: 3, ToTgID: 2, AmountRub: 300, IsPaid: true, IsReceived: true},
		{ID: 13, FromTgID: 3, ToTgID: 1, AmountRub: 200, IsReceived: true},
	})
	if m == nil || len(m.InlineKeyboard) != 4 {
		t.Fatalf("ждём 4 строки (2 перевода, общая, приложение): %+v", m)
	}
	rows := m.InlineKeyboard
	if len(rows[0]) != 1 || len(rows[1]) != 1 {
		t.Fatalf("кнопки переводов — по одной в строке: %+v", rows)
	}
	if got, want := rows[0][0].Text, "🟢Евгений → @zakhaarovv · 500₽"; got != want {
		t.Errorf("кнопка 1: %q, want %q", got, want)
	}
	if got, want := rows[1][0].Text, "Очень Длинное Имя Игрока → 🟢Евгений · 200₽"; got != want {
		t.Errorf("кнопка 3: %q, want %q", got, want)
	}
	want := []string{"settle:7:11", "settle:7:13", "settle:7", "url:https://t.me/bot/app?startapp=g7"}
	if got := callbacks(m); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("кнопки %v, want %v", got, want)
	}
	if rows[2][0].Text != "✅ Я оплатил / получил — все мои" {
		t.Errorf("общая кнопка: %q", rows[2][0].Text)
	}
	for _, d := range callbacks(m) {
		if len(d) > 64 {
			t.Errorf("callback_data длиннее 64 байт: %q", d)
		}
	}
}

// Больше шести открытых переводов — всё равно по одной полной кнопке в строке.
func TestSettleMarkupManyTransfers(t *testing.T) {
	h := settleHandler(false)
	var ss []domain.Settlement
	for i := 1; i <= 8; i++ {
		ss = append(ss, domain.Settlement{ID: int64(100 + i), FromTgID: 1, ToTgID: 2, AmountRub: i * 100})
	}
	ss[1].IsPaid, ss[1].IsReceived = true, true // второй закрыт — 7 открытых
	ss[2].IsReceived = true                     // третий отмечен получателем
	m := h.settleMarkup(context.Background(), 7, ss)
	if m == nil {
		t.Fatal("клавиатура nil")
	}
	rows := m.InlineKeyboard
	// 7 переводов по одному в строке плюс общая; приложения нет.
	if len(rows) != 8 {
		t.Fatalf("строк %d, want 8: %+v", len(rows), rows)
	}
	for i, row := range rows {
		if len(row) != 1 {
			t.Errorf("строка %d: %d кнопок, want 1", i, len(row))
		}
	}
	if got, want := rows[0][0].Text, "Евгений → @zakhaarovv · 100₽"; got != want {
		t.Errorf("первая кнопка: %q, want %q", got, want)
	}
	if got, want := rows[1][0].Text, "Евгений → 🟢@zakhaarovv · 300₽"; got != want {
		t.Errorf("вторая кнопка: %q, want %q", got, want)
	}
	if rows[1][0].CallbackData != "settle:7:103" || rows[6][0].CallbackData != "settle:7:108" || rows[7][0].CallbackData != "settle:7" {
		t.Errorf("callback: %+v", rows)
	}
}

// Аномально длинное имя обрезается с многоточием, чтобы сумма не терялась.
func TestSettleButtonNameLimit(t *testing.T) {
	h := settleHandler(false)
	m := h.settleMarkup(context.Background(), 7, []domain.Settlement{{ID: 11, FromTgID: 4, ToTgID: 1, AmountRub: 900}})
	got := m.InlineKeyboard[0][0].Text
	name := strings.TrimSuffix(got, " → Евгений · 900₽")
	if name == got {
		t.Fatalf("подпись %q без получателя и суммы", got)
	}
	if r := []rune(name); len(r) != settleButtonNameRunes || !strings.HasSuffix(name, "…") ||
		!strings.HasPrefix("Аномально Длинное Имя Игрока Без Username Вообще", strings.TrimSuffix(name, "…")) {
		t.Errorf("имя %q: ждём %d символов с многоточием", name, settleButtonNameRunes)
	}
}

// Всё закрыто — остаётся только кнопка приложения (или ничего).
func TestSettleMarkupAllClosed(t *testing.T) {
	ss := []domain.Settlement{{ID: 11, FromTgID: 1, ToTgID: 2, AmountRub: 500, IsPaid: true, IsReceived: true}}
	m := settleHandler(true).settleMarkup(context.Background(), 7, ss)
	if got := callbacks(m); len(got) != 1 || got[0] != "url:https://t.me/bot/app?startapp=g7" {
		t.Errorf("ждём только приложение: %v", got)
	}
	if m := settleHandler(false).settleMarkup(context.Background(), 7, ss); m != nil {
		t.Errorf("без приложения ждём nil: %+v", m)
	}
}

// toggleRepo — переводы игры 3 для проверки кнопки одного перевода.
type toggleRepo struct {
	interfaces.SettlementRepository
	res domain.SettlementMark
	err error
}

func (r toggleRepo) MarkOne(context.Context, int64, int64, int64, *bool) (domain.SettlementMark, error) {
	return r.res, r.err
}
func (toggleRepo) MarkByPlayer(context.Context, int64, int64) (int64, error) { return 0, nil }
func (toggleRepo) ListByGame(_ context.Context, gameID int64) ([]domain.Settlement, error) {
	return []domain.Settlement{{ID: 11, GameID: gameID, FromTgID: 1, ToTgID: 2, AmountRub: 1000, IsPaid: true}}, nil
}

type statusGames struct {
	interfaces.GameRepository
	status domain.GameStatus
}

func (g statusGames) GetByID(_ context.Context, id int64) (*domain.Game, error) {
	return &domain.Game{ID: id, ChatID: 5, Status: g.status}, nil
}

// Ответы на нажатия кнопок под планом переводов.
func TestSettleCallbackAnswers(t *testing.T) {
	cases := []struct {
		name   string
		data   string
		status domain.GameStatus
		repo   toggleRepo
		answer string
		edited bool
	}{
		{"отметка", "settle:3:11", domain.GameStatusFinished, toggleRepo{res: domain.SettlementMarked}, "Отмечено ✅", true},
		{"снятие", "settle:3:11", domain.GameStatusFinished, toggleRepo{res: domain.SettlementUnmarked}, "Отметка снята", true},
		{"чужой", "settle:3:11", domain.GameStatusFinished, toggleRepo{res: domain.SettlementNotYours}, "Это не ваш перевод", false},
		{"закрыт", "settle:3:11", domain.GameStatusFinished, toggleRepo{res: domain.SettlementClosed}, "Перевод уже закрыт", false},
		{"нет перевода", "settle:3:99", domain.GameStatusFinished, toggleRepo{err: infrapg.ErrNoRows}, "Перевод не найден.", false},
		{"не завершена", "settle:3:11", domain.GameStatusActive, toggleRepo{}, "Игра не завершена.", false},
		{"общая: уже", "settle:3", domain.GameStatusFinished, toggleRepo{}, "Уже отмечено.", false},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const user = `{"id":1,"is_bot":false,"first_name":"Евгений"}`
			const chat = `{"id":5,"type":"private"}`
			api := &fakeBotAPI{updates: []string{fmt.Sprintf(
				`{"update_id":%d,"callback_query":{"id":"a","from":%s,"chat_instance":"x","data":%q,`+
					`"message":{"message_id":10,"date":1,"chat":%s,"text":"план"}}}`, i+1, user, tc.data, chat)}}
			games := service.NewGameService(statusGames{status: tc.status}, nil, nil, nil, tc.repo, nil, nil, nil, nil)
			h := NewHandler(tgforum.NewTracker(), games, service.NewPlayerService(settlePlayers()), nil, nil, noTopics{})
			bot := newTestBot(t, api, h)

			answers := runUntil(t, bot, api, "answerCallbackQuery", 1)
			if got, _ := answers[0].body["text"].(string); got != tc.answer {
				t.Errorf("ответ %q, want %q", got, tc.answer)
			}
			edits := api.byMethod("editMessageText")
			if tc.edited != (len(edits) == 1) {
				t.Fatalf("правок сообщения %d, want edited=%v", len(edits), tc.edited)
			}
			if tc.edited {
				assertHTML(t, "план", edits[0].body, "• 🟢"+linkEvgeny+" → @zakhaarovv: 1000₽")
				if !strings.Contains(fmt.Sprint(edits[0].body["reply_markup"]), "settle:3:11") {
					t.Errorf("нет кнопки перевода: %v", edits[0].body["reply_markup"])
				}
			}
		})
	}
}
