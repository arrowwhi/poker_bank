package telegram

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tg "github.com/arrowwhi/infrastructure/telegram"

	"poker_bank/internal/domain"
	"poker_bank/internal/interfaces"
	"poker_bank/internal/pkg/tgforum"
	"poker_bank/internal/service"
)

// Проверки того, что сообщения бота уходят в Telegram с parse_mode=HTML, ссылки
// на профиль не экранированы, а пользовательский ввод и литералы — экранированы.

const linkEvgeny = `<a href="tg://user?id=1">Евгений</a>`

func htmlTestPlayers() mapPlayers {
	return mapPlayers{
		1: {TelegramUserID: 1, DisplayName: "Евгений"},
		2: {TelegramUserID: 2, Username: "zakhaarovv"},
	}
}

// newTestBot создаёт бота поверх фейкового Bot API и регистрирует в нём обработчик.
func newTestBot(t *testing.T, api *fakeBotAPI, h *Handler) *tg.Bot {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)

	cfg := tg.DefaultConfig("123:TEST")
	cfg.API.BaseURL = srv.URL
	cfg.Mode = "polling"
	cfg.SetCommands = false
	bot, err := tg.New(cfg)
	if err != nil {
		t.Fatalf("new bot: %v", err)
	}
	h.Register(bot)
	return bot
}

// runUntil запускает бота и ждёт, пока фейковый API получит count вызовов method.
func runUntil(t *testing.T, bot *tg.Bot, api *fakeBotAPI, method string, count int) []apiCall {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- bot.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("бот не остановился")
		}
	}()

	deadline := time.Now().Add(10 * time.Second)
	for len(api.byMethod(method)) < count {
		if time.Now().After(deadline) {
			t.Fatalf("не дождались %s: %+v", method, api.calls)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return api.byMethod(method)
}

func assertHTML(t *testing.T, what string, body map[string]any, want string) {
	t.Helper()
	text, _ := body["text"].(string)
	if body["parse_mode"] != "HTML" {
		t.Errorf("%s: parse_mode = %v, want HTML", what, body["parse_mode"])
	}
	if !strings.Contains(text, want) {
		t.Errorf("%s: текст %q не содержит %q", what, text, want)
	}
	if strings.Contains(text, "&lt;a") {
		t.Errorf("%s: ссылка экранирована: %q", what, text)
	}
}

// editInChat (путь RequestsClosed: expire-джоб, решения из Mini App) правит сообщение
// запроса HTML-текстом со ссылкой на игрока.
func TestRequestsClosedEditsWithMention(t *testing.T) {
	api := &fakeBotAPI{}
	h := NewHandler(tgforum.NewTracker(), nil, service.NewPlayerService(htmlTestPlayers()), nil, nil, noTopics{})
	newTestBot(t, api, h)

	msgID := int64(77)
	h.RequestsClosed(context.Background(), []domain.PendingAction{{
		ID: 1, ActionType: domain.ActionJoin, RequesterTgID: 1, TargetTgID: 1,
		Status: domain.PendingStatusExpired, ChatID: -100, MessageID: &msgID,
	}})

	edits := api.byMethod("editMessageText")
	if len(edits) != 1 {
		t.Fatalf("editMessageText: %+v", api.calls)
	}
	assertHTML(t, "истёкший запрос", edits[0].body, "⏰ JOIN истёк. — "+linkEvgeny)
	if edits[0].body["message_id"] != float64(77) {
		t.Errorf("message_id = %v", edits[0].body["message_id"])
	}
}

type settleGames struct {
	interfaces.GameRepository
}

func (settleGames) GetByID(_ context.Context, id int64) (*domain.Game, error) {
	return &domain.Game{ID: id, ChatID: 5, Status: domain.GameStatusFinished}, nil
}

type settleRepo struct {
	interfaces.SettlementRepository
}

func (settleRepo) MarkByPlayer(context.Context, int64, int64) (int64, error) { return 1, nil }
func (settleRepo) ListByGame(_ context.Context, gameID int64) ([]domain.Settlement, error) {
	return []domain.Settlement{{GameID: gameID, FromTgID: 1, ToTgID: 2, AmountRub: 1000, IsPaid: true}}, nil
}

// Кнопка settle: перерисовывает план переводов через Context.Edit — HTML, ссылка
// и отметка 🟢 на месте.
func TestSettleCallbackEditsWithMention(t *testing.T) {
	const user = `{"id":1,"is_bot":false,"first_name":"Евгений"}`
	const chat = `{"id":5,"type":"private"}`
	api := &fakeBotAPI{updates: []string{
		`{"update_id":1,"callback_query":{"id":"a","from":` + user + `,"chat_instance":"x","data":"settle:3",` +
			`"message":{"message_id":10,"date":1,"chat":` + chat + `,"text":"план"}}}`,
	}}
	games := service.NewGameService(settleGames{}, nil, nil, nil, settleRepo{}, nil, nil, nil, nil)
	h := NewHandler(tgforum.NewTracker(), games, service.NewPlayerService(htmlTestPlayers()), nil, nil, noTopics{})
	bot := newTestBot(t, api, h)

	edits := runUntil(t, bot, api, "editMessageText", 1)
	assertHTML(t, "план переводов", edits[0].body, "1. 🟢"+linkEvgeny+" → @zakhaarovv: 1000₽")
}

// В ответах на команды экранируются пользовательский @username и угловые скобки подсказок.
func TestCommandRepliesEscapeInput(t *testing.T) {
	const user = `{"id":1,"is_bot":false,"first_name":"Евгений"}`
	const chat = `{"id":5,"type":"private"}`
	cmd := func(id int, text string, cmdLen int) string {
		return fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"date":1,"from":%s,"chat":%s,"text":%q,`+
			`"entities":[{"type":"bot_command","offset":0,"length":%d}]}}`, id, id, user, chat, text, cmdLen)
	}
	api := &fakeBotAPI{updates: []string{
		cmd(1, `/stats @a<b>&c`, 6),
		cmd(2, `/cashout`, 8),
	}}
	h := NewHandler(tgforum.NewTracker(), nil, service.NewPlayerService(htmlTestPlayers()), nil, nil, noTopics{})
	bot := newTestBot(t, api, h)

	sent := runUntil(t, bot, api, "sendMessage", 2)
	byText := map[string]map[string]any{}
	for _, s := range sent {
		text, _ := s.body["text"].(string)
		byText[text] = s.body
	}
	for _, want := range []string{
		"❌ Игрок @a&lt;b&gt;&amp;c не найден.",
		"Использование: /cashout &lt;chips&gt;",
	} {
		body, ok := byText[want]
		if !ok {
			t.Errorf("нет ответа %q среди %v", want, byText)
			continue
		}
		if body["parse_mode"] != "HTML" {
			t.Errorf("%q: parse_mode = %v", want, body["parse_mode"])
		}
	}
}
