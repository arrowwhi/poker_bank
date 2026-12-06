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

// SettlementToggle — итог переключения отметки игрока на одном переводе.
type SettlementToggle int

const (
	// SettlementMarked — отметка поставлена («оплатил» или «получил»).
	SettlementMarked SettlementToggle = iota + 1
	// SettlementUnmarked — отметка снята.
	SettlementUnmarked
	// SettlementNotYours — игрок не отправитель и не получатель перевода.
	SettlementNotYours
	// SettlementClosed — перевод отмечен обеими сторонами, менять его нельзя.
	SettlementClosed
)

// Closed сообщает, что перевод отмечен и отправителем, и получателем.
func (s *Settlement) Closed() bool { return s.IsPaid && s.IsReceived }
