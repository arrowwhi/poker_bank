//nolint:revive // interfaces is an internal package name
package interfaces

import (
	"context"
	"time"

	"poker_bank/internal/domain"
)

// PlayerRepository defines persistence operations for players.
type PlayerRepository interface {
	Upsert(ctx context.Context, player *domain.Player) error
	GetByID(ctx context.Context, tgID int64) (*domain.Player, error)
	GetByUsername(ctx context.Context, username string) (*domain.Player, error)
}

// GameRepository defines persistence operations for games.
type GameRepository interface {
	Create(ctx context.Context, game *domain.Game) (int64, error)
	GetByID(ctx context.Context, id int64) (*domain.Game, error)
	// LockByID — GetByID с блокировкой строки до конца транзакции (FOR UPDATE).
	LockByID(ctx context.Context, id int64) (*domain.Game, error)
	GetActiveByChat(ctx context.Context, chatID int64) (*domain.Game, error)
	ListFinishedByChat(ctx context.Context, chatID int64, limit int) ([]domain.Game, error)
	ListActiveByPlayer(ctx context.Context, tgID int64) ([]domain.Game, error)
	ListVisible(ctx context.Context, tgID, chatID int64, status domain.GameStatus, limit int) ([]domain.Game, error)
	// GetLastByChatStatus — последняя по started_at игра группы в заданном статусе; nil, если таких нет.
	GetLastByChatStatus(ctx context.Context, chatID int64, status domain.GameStatus) (*domain.Game, error)
	Number(ctx context.Context, g *domain.Game) (int, error)
	SetSettleMessageID(ctx context.Context, id, messageID int64) error
	GetSettleMessageID(ctx context.Context, id int64) (*int64, error)
	// ClaimSettleReminders атомарно отбирает завершённые игры с незакрытыми переводами,
	// которым пора напомнить, и сразу засчитывает им напоминание.
	ClaimSettleReminders(ctx context.Context, interval time.Duration, maxCount int) ([]domain.SettleReminder, error)
	// UpdateDealer, Finish и Cancel меняют только активную игру; иначе — ошибка с infrapg.ErrNoRows.
	UpdateDealer(ctx context.Context, id int64, dealerTgID int64) error
	Finish(ctx context.Context, params FinishGameParams) error
	Cancel(ctx context.Context, id int64) error
}

// FinishGameParams carries all data needed to atomically finish a game.
type FinishGameParams struct {
	GameID       int64
	Results      []domain.GameResult
	Settlements  []domain.Settlement
	BankDeltaRub int
}

// LedgerRepository defines persistence operations for ledger entries.
type LedgerRepository interface {
	Create(ctx context.Context, entry *domain.LedgerEntry) (int64, error)
	ListByGame(ctx context.Context, gameID int64) ([]domain.LedgerEntry, error)
	VoidLastN(ctx context.Context, gameID int64, n int) ([]domain.LedgerEntry, error)
	GetBank(ctx context.Context, gameID int64) (int, error)
}

// ParticipantRepository defines persistence operations for game participants.
type ParticipantRepository interface {
	Create(ctx context.Context, p *domain.Participant) error
	GetByPlayer(ctx context.Context, gameID int64, playerTgID int64) (*domain.Participant, error)
	ListByGame(ctx context.Context, gameID int64) ([]domain.Participant, error)
	ListActive(ctx context.Context, gameID int64) ([]domain.Participant, error)
	SetActive(ctx context.Context, gameID int64, playerTgID int64, active bool) error
	// Delete removes the participant row: used when the player's only buy-in is undone.
	Delete(ctx context.Context, gameID int64, playerTgID int64) error
}

// PendingActionRepository defines persistence operations for pending actions.
type PendingActionRepository interface {
	Create(ctx context.Context, action *domain.PendingAction) (int64, error)
	GetByID(ctx context.Context, id int64) (*domain.PendingAction, error)
	GetPending(ctx context.Context, gameID int64, targetTgID int64, actionType domain.ActionType) (*domain.PendingAction, error)
	ListPendingByGame(ctx context.Context, gameID int64) ([]domain.PendingAction, error)
	Resolve(ctx context.Context, id int64, status domain.PendingStatus, resolvedByTgID int64) (*domain.PendingAction, error)
	CancelByPlayer(ctx context.Context, gameID int64, playerTgID int64) ([]domain.PendingAction, error)
	ExpireOlderThan(ctx context.Context, olderThan time.Duration) ([]domain.PendingAction, error)
	SetMessageID(ctx context.Context, id, messageID int64) error
	ListByTarget(ctx context.Context, gameID, targetTgID int64, limit int) ([]domain.PendingAction, error)
	CancelOne(ctx context.Context, id, byTgID int64) (*domain.PendingAction, error)
	CancelByGame(ctx context.Context, gameID int64) ([]domain.PendingAction, error)
}

// GameResultRepository defines persistence operations for game results.
type GameResultRepository interface {
	InsertBulk(ctx context.Context, results []domain.GameResult) error
	ListByGame(ctx context.Context, gameID int64) ([]domain.GameResult, error)
	ListByPlayer(ctx context.Context, playerTgID int64, chatID int64) ([]domain.GameResult, error)
	GetLeaderboard(ctx context.Context, chatID int64) ([]domain.PlayerChatStats, error)
	ListHistory(ctx context.Context, playerTgID, chatID int64) ([]domain.PlayerGameResult, error)
	LeaderboardSince(ctx context.Context, chatID int64, since *time.Time) ([]domain.PlayerChatStats, error)
}

// SettlementRepository defines persistence operations for settlements.
type SettlementRepository interface {
	ListByGame(ctx context.Context, gameID int64) ([]domain.Settlement, error)
	// MarkByPlayer marks every unpaid outgoing settlement of the player as paid and
	// every unreceived incoming one as received. Returns the number of changed rows.
	MarkByPlayer(ctx context.Context, gameID, tgID int64) (int64, error)
	// MarkOne ставит или снимает отметку игрока на одном переводе игры (отправитель —
	// «оплатил», получатель — «получил»): want == nil — переключить, иначе установить
	// (идемпотентно). Снять отметку с закрытого перевода нельзя. Перевода нет в игре —
	// ошибка, оборачивающая infrapg.ErrNoRows.
	MarkOne(ctx context.Context, gameID, settlementID, tgID int64, want *bool) (domain.SettlementMark, error)
	ListOpenByPlayer(ctx context.Context, tgID int64) ([]domain.Settlement, error)
}

// ChatRepository defines persistence operations for groups and their known members.
type ChatRepository interface {
	Upsert(ctx context.Context, c *domain.Chat) error
	TouchMember(ctx context.Context, chatID, tgID int64) error
	RemoveMember(ctx context.Context, chatID, tgID int64) error
	Get(ctx context.Context, id int64) (*domain.Chat, error)
	// ListByMember returns the chats the user is a known member of, most recently
	// seen first, with the number of finished games and the end of the latest one.
	ListByMember(ctx context.Context, tgID int64) ([]domain.ChatActivity, error)
	IsMember(ctx context.Context, chatID, tgID int64) (bool, error)
	ListMembers(ctx context.Context, chatID int64) ([]domain.Player, error)
	CountMembers(ctx context.Context, chatID int64) (int, error)
}

// TxManager runs fn in a database transaction carried by ctx: repositories called
// with that ctx take part in it.
type TxManager interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// ChatTopicRepository defines persistence operations for chat-to-topic bindings.
type ChatTopicRepository interface {
	Get(ctx context.Context, chatID int64) (*domain.ChatTopic, error)
	Set(ctx context.Context, chatID int64, topicID int64, setByTgID int64) error
	Delete(ctx context.Context, chatID int64) error
}

// FSMStateRepository defines persistence operations for FSM states.
type FSMStateRepository interface {
	Get(ctx context.Context, chatID int64, userTgID int64) (*domain.FSMState, error)
	Set(ctx context.Context, state *domain.FSMState) error
	Delete(ctx context.Context, chatID int64, userTgID int64) error
}

// SheetsExporter duplicates a game's progress into an external spreadsheet.
type SheetsExporter interface {
	// CreateGameSheet creates a new sheet for the game and writes its initial state.
	CreateGameSheet(ctx context.Context, gameID int64) error
	// SyncGame recomputes the game's current state from the ledger and rewrites
	// the existing sheet created by CreateGameSheet.
	SyncGame(ctx context.Context, gameID int64) error
}
