package telegram

import (
	"fmt"
	"html"
	"strings"

	tg "github.com/arrowwhi/infrastructure/telegram"

	"poker_bank/internal/domain"
)

// Имена игроков. Сообщения бота в чат уходят с parse_mode=HTML, поэтому имя —
// playerMention: @username или, если его нет, ссылка tg://user?id=… на профиль
// (иначе игрока без username не отличить от тёзки). Во всплывающие ответы кнопок
// (Respond) и в JSON API эти строки не попадают.

// playerMention — @username или HTML-ссылка на профиль с экранированным именем.
// Неизвестный игрок (nil) — просто id<N>.
func playerMention(p *domain.Player, fallbackID int64) string {
	if p == nil {
		return fmt.Sprintf("id%d", fallbackID)
	}
	if p.Username != "" {
		return "@" + html.EscapeString(p.Username)
	}
	id := playerID(p, fallbackID)
	name := strings.TrimSpace(p.DisplayName)
	if name == "" {
		name = fmt.Sprintf("id%d", id)
	}
	return fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, id, html.EscapeString(name))
}

// playerPlainName — имя игрока без упоминания: экранированный display name, иначе
// username без «@», иначе id<N>. Такое имя не пингует игрока и не ссылается на профиль.
func playerPlainName(p *domain.Player, fallbackID int64) string {
	if p == nil {
		return fmt.Sprintf("id%d", fallbackID)
	}
	if name := strings.TrimSpace(p.DisplayName); name != "" {
		return html.EscapeString(name)
	}
	if p.Username != "" {
		return html.EscapeString(p.Username)
	}
	return fmt.Sprintf("id%d", playerID(p, fallbackID))
}

// userMention — playerMention для отправителя обновления.
func userMention(u *tg.User, fallbackID int64) string {
	return playerMention(userPlayer(u), fallbackID)
}

func userPlayer(u *tg.User) *domain.Player {
	if u == nil {
		return nil
	}
	return &domain.Player{TelegramUserID: u.ID, Username: u.Username, DisplayName: u.FirstName + " " + u.LastName}
}

func playerID(p *domain.Player, fallbackID int64) int64 {
	if p.TelegramUserID != 0 {
		return p.TelegramUserID
	}
	return fallbackID
}
