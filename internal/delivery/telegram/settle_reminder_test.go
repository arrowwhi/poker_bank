package telegram

import (
	"context"
	"strings"
	"testing"

	tg "github.com/arrowwhi/infrastructure/telegram"

	"poker_bank/internal/domain"
	"poker_bank/internal/interfaces"
	"poker_bank/internal/pkg/tgforum"
	"poker_bank/internal/service"
)

// reminderSettlements — переводы игры для напоминания.
type reminderSettlements struct {
	interfaces.SettlementRepository
	list []domain.Settlement
}

func (r reminderSettlements) ListByGame(context.Context, int64) ([]domain.Settlement, error) {
	return r.list, nil
}

func reminderPlayers() mapPlayers {
	return mapPlayers{
		1: {TelegramUserID: 1, DisplayName: "Евгений"},
		2: {TelegramUserID: 2, Username: "zakhaarovv"},
		3: {TelegramUserID: 3, Username: "petya", DisplayName: "Петя"},
		4: {TelegramUserID: 4, Username: "vasya", DisplayName: "Вася"},
		5: {TelegramUserID: 5, Username: "closedfrom"},
		6: {TelegramUserID: 6, Username: "closedto"},
		7: {TelegramUserID: 7, Username: "kolya", DisplayName: "Коля <b>"},
	}
}

func reminderList() []domain.Settlement {
	return []domain.Settlement{
		// Не оплачен: пингуем отправителя, получателя — простым именем.
		{GameID: 12, FromTgID: 3, ToTgID: 4, AmountRub: 500},
		{GameID: 12, FromTgID: 7, ToTgID: 1, AmountRub: 200},
		// Оплачен, получение не подтверждено: пингуем получателя.
		{GameID: 12, FromTgID: 1, ToTgID: 2, AmountRub: 300, IsPaid: true},
		// Закрыт — в напоминание не попадает.
		{GameID: 12, FromTgID: 5, ToTgID: 6, AmountRub: 100, IsPaid: true, IsReceived: true},
	}
}

func TestSettleReminderText(t *testing.T) {
	players := reminderPlayers()
	lookup := func(id int64) *domain.Player { return players[id] }

	got := settleReminderText(12, reminderList(), lookup, true)
	want := "⏰ Расчёты по игре #12 ещё не закрыты.\n" +
		"\nНе отмечен перевод:\n" +
		"• @petya → Вася: 500₽\n" +
		"• @kolya → Евгений: 200₽\n" +
		"\nНе подтверждено получение:\n" +
		"• @zakhaarovv ← Евгений: 300₽\n" +
		"\nОтметьте кнопкой под планом переводов или в приложении."
	if got != want {
		t.Errorf("текст:\n%s\nwant:\n%s", got, want)
	}

	// Только неоплаченные — блока «получение» нет; без приложения — без упоминания о нём.
	got = settleReminderText(12, reminderList()[:1], lookup, false)
	if strings.Contains(got, "Не подтверждено получение") || !strings.HasSuffix(got, "Отметьте кнопкой под планом переводов.") {
		t.Errorf("только неоплаченные: %q", got)
	}

	// Только неподтверждённые — блока «перевод» нет.
	got = settleReminderText(12, reminderList()[2:], lookup, false)
	if strings.Contains(got, "Не отмечен перевод") || !strings.Contains(got, "@zakhaarovv ← Евгений") {
		t.Errorf("только неподтверждённые: %q", got)
	}

	// Всё закрыто — напоминать не о чем.
	if got = settleReminderText(12, reminderList()[3:], lookup, true); got != "" {
		t.Errorf("всё закрыто: %q", got)
	}

	// Имя без упоминания экранируется.
	got = settleReminderText(12, []domain.Settlement{{FromTgID: 3, ToTgID: 7, AmountRub: 1}}, lookup, false)
	if !strings.Contains(got, "@petya → Коля &lt;b&gt;: 1₽") {
		t.Errorf("экранирование: %q", got)
	}
}

// Напоминание уходит ответом на план переводов и пингует только тех, от кого ждут действия.
func TestSettleReminderReplies(t *testing.T) {
	api := &fakeBotAPI{}
	games := service.NewGameService(settleGames{}, nil, nil, nil, reminderSettlements{list: reminderList()}, nil, nil, nil, nil)
	h := NewHandler(tgforum.NewTracker(), games, service.NewPlayerService(reminderPlayers()), nil, nil, noTopics{})
	newTestBot(t, api, h)

	h.SettleReminder(context.Background(), domain.SettleReminder{GameID: 12, ChatID: -100, SettleMessageID: 42})

	sent := api.byMethod("sendMessage")
	if len(sent) != 1 {
		t.Fatalf("sendMessage: %+v", api.calls)
	}
	body := sent[0].body
	if body["reply_to_message_id"] != float64(42) || body["chat_id"] != float64(-100) {
		t.Errorf("reply_to_message_id/chat_id: %v", body)
	}
	assertHTML(t, "напоминание", body, "• @petya → Вася: 500₽")
	text, _ := body["text"].(string)
	for _, want := range []string{"@petya", "@kolya", "@zakhaarovv"} {
		if !strings.Contains(text, want) {
			t.Errorf("нет упоминания %s: %q", want, text)
		}
	}
	for _, bad := range []string{"@vasya", "tg://user?id=4", "tg://user?id=1", "closedfrom", "closedto"} {
		if strings.Contains(text, bad) {
			t.Errorf("лишнее %q в тексте: %q", bad, text)
		}
	}
}

// Ответить не удалось (план удалён) — то же напоминание уходит обычным сообщением.
func TestSettleReminderFallbackWithoutReply(t *testing.T) {
	api := &fakeBotAPI{replyError: "Bad Request: message to be replied not found"}
	games := service.NewGameService(settleGames{}, nil, nil, nil, reminderSettlements{list: reminderList()}, nil, nil, nil, nil)
	h := NewHandler(tgforum.NewTracker(), games, service.NewPlayerService(reminderPlayers()), nil, nil, noTopics{})
	newTestBot(t, api, h)

	h.SettleReminder(context.Background(), domain.SettleReminder{GameID: 12, ChatID: -100, SettleMessageID: 42})

	sent := api.byMethod("sendMessage")
	if len(sent) != 2 {
		t.Fatalf("sendMessage: %+v", api.calls)
	}
	if sent[0].body["reply_to_message_id"] != float64(42) {
		t.Errorf("первая попытка без reply: %v", sent[0].body)
	}
	if _, ok := sent[1].body["reply_to_message_id"]; ok {
		t.Errorf("повтор с reply: %v", sent[1].body)
	}
	if sent[0].body["text"] != sent[1].body["text"] {
		t.Errorf("тексты различаются: %v / %v", sent[0].body["text"], sent[1].body["text"])
	}
}

// Прочая ошибка отправки (не «сообщение не найдено») — без повтора, чтобы не задвоить напоминание.
func TestSettleReminderNoRetryOnOtherError(t *testing.T) {
	api := &fakeBotAPI{replyError: "Bad Request: not enough rights to send text messages to the chat"}
	games := service.NewGameService(settleGames{}, nil, nil, nil, reminderSettlements{list: reminderList()}, nil, nil, nil, nil)
	h := NewHandler(tgforum.NewTracker(), games, service.NewPlayerService(reminderPlayers()), nil, nil, noTopics{})
	newTestBot(t, api, h)

	h.SettleReminder(context.Background(), domain.SettleReminder{GameID: 12, ChatID: -100, SettleMessageID: 42})

	if sent := api.byMethod("sendMessage"); len(sent) != 1 {
		t.Fatalf("sendMessage: want 1 попытку, got %+v", sent)
	}
}

func TestIsReplyTargetNotFound(t *testing.T) {
	for desc, want := range map[string]bool{
		"Bad Request: message to be replied not found": true,
		"Bad Request: REPLIED MESSAGE NOT FOUND":       true,
		"Bad Request: chat not found":                  false,
		"Bad Request: message is not modified":         false,
	} {
		if got := isReplyTargetNotFound(&tg.APIError{Code: 400, Description: desc}); got != want {
			t.Errorf("%q: got %v, want %v", desc, got, want)
		}
	}
	if isReplyTargetNotFound(context.DeadlineExceeded) {
		t.Error("таймаут принят за «сообщение не найдено»")
	}
}

// Все переводы уже закрыты — ничего не отправляется.
func TestSettleReminderSkipsClosed(t *testing.T) {
	api := &fakeBotAPI{}
	closed := reminderList()[3:]
	games := service.NewGameService(settleGames{}, nil, nil, nil, reminderSettlements{list: closed}, nil, nil, nil, nil)
	h := NewHandler(tgforum.NewTracker(), games, service.NewPlayerService(reminderPlayers()), nil, nil, noTopics{})
	newTestBot(t, api, h)

	h.SettleReminder(context.Background(), domain.SettleReminder{GameID: 12, ChatID: -100, SettleMessageID: 42})

	if sent := api.byMethod("sendMessage"); len(sent) != 0 {
		t.Fatalf("sendMessage: %+v", sent)
	}
}
