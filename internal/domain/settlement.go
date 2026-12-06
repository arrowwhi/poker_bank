package domain

import "time"

// Settlement describes a debt payment owed from one player to another after a game.
type Settlement struct {
	ID         int64
	GameID     int64
	FromTgID   int64
	ToTgID     int64
	AmountRub  int
	IsPaid     bool
	PaidAt     *time.Time
	IsReceived bool
	ReceivedAt *time.Time
}

// SettleReminder — завершённая игра, по которой пора напомнить о незакрытых переводах:
// ответом на сообщение с планом переводов в чате игры.
type SettleReminder struct {
	GameID          int64
	ChatID          int64
	SettleMessageID int64
}

// SettlementMark — итог установки или переключения отметки игрока на одном переводе.
type SettlementMark int

const (
	// SettlementMarked — отметка поставлена («оплатил» или «получил»).
	SettlementMarked SettlementMark = iota + 1
	// SettlementUnmarked — отметка снята.
	SettlementUnmarked
	// SettlementAlreadyMarked — отметка уже стояла, ничего не изменилось.
	SettlementAlreadyMarked
	// SettlementAlreadyUnmarked — отметки уже не было, ничего не изменилось.
	SettlementAlreadyUnmarked
	// SettlementNotYours — игрок не отправитель и не получатель перевода.
	SettlementNotYours
	// SettlementClosed — перевод отмечен обеими сторонами, снять отметку нельзя.
	SettlementClosed
)

// Closed сообщает, что перевод отмечен и отправителем, и получателем.
func (s *Settlement) Closed() bool { return s.IsPaid && s.IsReceived }
