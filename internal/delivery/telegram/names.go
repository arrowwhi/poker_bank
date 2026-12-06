package telegram

import (
	"fmt"
	"html"
	"strings"

	tg "github.com/arrowwhi/infrastructure/telegram"

	"poker_bank/internal/domain"
)

// Имена игроков. Сообщения бота в чат уходят с parse_mode=HTML, поэтому для них —
// playerMention: @username или, если его нет, ссылка tg://user?id=… на профиль
// (иначе игрока без username не отличить от тёзки). Для всплывающих ответов кнопок
// и всего, где разметки нет, — playerLabel: то же без тегов.

// playerLabel — @username, полное имя или id<N> обычным текстом.
func playerLabel(p *domain.Player, fallbackID int64) string {
	if p == nil {
		return fmt.Sprintf("id%d", fallbackID)
	}
	if p.Username != "" {
		return "@" + p.Username
	}
	if name := strings.TrimSpace(p.DisplayName); name != "" {
		return name
	}
	return fmt.Sprintf("id%d", playerID(p, fallbackID))
}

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
