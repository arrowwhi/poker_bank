package telegram

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	tg "github.com/arrowwhi/infrastructure/telegram"

	"poker_bank/internal/domain"
	"poker_bank/internal/pkg/tgforum"
	"poker_bank/internal/service"
)

func TestPlayerMention(t *testing.T) {
	tests := []struct {
		name string
		p    *domain.Player
		want string
	}{
		{"username", &domain.Player{TelegramUserID: 7, Username: "petya", DisplayName: "Пётр"}, "@petya"},
		{"без username", &domain.Player{TelegramUserID: 42, DisplayName: " Евгений Иванов "},
			`<a href="tg://user?id=42">Евгений Иванов</a>`},
		{"спецсимволы в имени", &domain.Player{TelegramUserID: 42, DisplayName: "<b>Tom & Jerry</b>"},
			`<a href="tg://user?id=42">&lt;b&gt;Tom &amp; Jerry&lt;/b&gt;</a>`},
		{"пустое имя", &domain.Player{TelegramUserID: 42, DisplayName: "  "}, `<a href="tg://user?id=42">id42</a>`},
		{"id из fallback", &domain.Player{DisplayName: "Аня"}, `<a href="tg://user?id=9">Аня</a>`},
		{"nil", nil, "id9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fallback := int64(9)
			if tt.p != nil && tt.p.TelegramUserID != 0 {
				fallback = tt.p.TelegramUserID
			}
			if got := playerMention(tt.p, fallback); got != tt.want {
				t.Errorf("playerMention = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUserMention(t *testing.T) {
	if got := userMention(&tg.User{ID: 5, Username: "ivan"}, 5); got != "@ivan" {
		t.Errorf("username: %q", got)
	}
	if got, want := userMention(&tg.User{ID: 5, FirstName: "Иван", LastName: "Петров"}, 5),
		`<a href="tg://user?id=5">Иван Петров</a>`; got != want {
		t.Errorf("имя и фамилия: %q, want %q", got, want)
	}
	if got, want := userMention(&tg.User{ID: 5, FirstName: "Иван"}, 5), `<a href="tg://user?id=5">Иван</a>`; got != want {
		t.Errorf("без фамилии: %q, want %q", got, want)
	}
	if got := userMention(nil, 5); got != "id5" {
		t.Errorf("nil: %q", got)
	}
}

type mapPlayers map[int64]*domain.Player

func (mapPlayers) Upsert(context.Context, *domain.Player) error { return nil }
func (m mapPlayers) GetByID(_ context.Context, id int64) (*domain.Player, error) {
	return m[id], nil
}
func (mapPlayers) GetByUsername(context.Context, string) (*domain.Player, error) {
	return nil, nil
}

// План переводов: игрок без username — ссылка на профиль, с username — @ник,
// а при повторной отрисовке (отметка 🟢) ссылка сохраняется.
func TestEndGameMessageMentions(t *testing.T) {
	players := mapPlayers{
		1: {TelegramUserID: 1, DisplayName: "Евгений & Ко"},
		2: {TelegramUserID: 2, Username: "zakhaarovv"},
	}
	h := NewHandler(nil, nil, service.NewPlayerService(players), nil, nil, nil)

	settlements := []domain.Settlement{{FromTgID: 1, ToTgID: 2, AmountRub: 1000}}
	got := h.buildEndGameMessage(context.Background(), 3, 0, settlements)
	want := `• <a href="tg://user?id=1">Евгений &amp; Ко</a> → @zakhaarovv: 1000₽`
	if !strings.Contains(got, want) {
		t.Errorf("план переводов:\n%s\nнет строки %q", got, want)
	}

	settlements[0].IsPaid = true
	got = h.buildEndGameMessage(context.Background(), 3, 0, settlements)
	if want := `• 🟢<a href="tg://user?id=1">Евгений &amp; Ко</a> → @zakhaarovv`; !strings.Contains(got, want) {
		t.Errorf("после отметки:\n%s\nнет строки %q", got, want)
	}

	if got, want := h.PlayerName(context.Background(), 1), `<a href="tg://user?id=1">Евгений &amp; Ко</a>`; got != want {
		t.Errorf("PlayerName = %q, want %q", got, want)
	}
}

type noTopics struct{}

func (noTopics) Get(context.Context, int64) (*domain.ChatTopic, error) { return nil, nil }
func (noTopics) Set(context.Context, int64, int64, int64) error        { return nil }
func (noTopics) Delete(context.Context, int64) error                   { return nil }

// Объявление из Mini App (Notifier.Announce + PlayerName) уходит в Telegram как HTML
// с неповреждённой ссылкой на профиль.
func TestAnnounceKeepsMention(t *testing.T) {
	api := &fakeBotAPI{}
	srv := httptest.NewServer(api)
	defer srv.Close()

	cfg := tg.DefaultConfig("123:TEST")
	cfg.API.BaseURL = srv.URL
	cfg.Mode = "polling"
	cfg.SetCommands = false
	bot, err := tg.New(cfg)
	if err != nil {
		t.Fatalf("new bot: %v", err)
	}

	players := mapPlayers{1: {TelegramUserID: 1, DisplayName: "Евгений"}}
	h := NewHandler(tgforum.NewTracker(), nil, service.NewPlayerService(players), nil, nil, noTopics{})
	h.Register(bot)

	ctx := context.Background()
	h.Announce(ctx, -100, "🎩 Роль дилера передана "+h.PlayerName(ctx, 1)+".")

	sent := api.byMethod("sendMessage")
	if len(sent) != 1 {
		t.Fatalf("sendMessage: %+v", api.calls)
	}
	body := sent[0].body
	text, _ := body["text"].(string)
	if want := `🎩 Роль дилера передана <a href="tg://user?id=1">Евгений</a>.`; text != want || body["parse_mode"] != "HTML" {
		t.Errorf("объявление: %v, want text %q", body, want)
	}
	if strings.Contains(text, "&lt;a") {
		t.Errorf("ссылка экранирована: %q", text)
	}
}
