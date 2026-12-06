package postgres

import (
	"context"
	"fmt"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"poker_bank/internal/domain"
)

// SettlementRepo is a PostgreSQL implementation of interfaces.SettlementRepository.
type SettlementRepo struct {
	db *infrapg.Pool
}

// NewSettlementRepo creates a new SettlementRepo backed by the given connection pool.
func NewSettlementRepo(db *infrapg.Pool) *SettlementRepo {
	return &SettlementRepo{db: db}
}

// ListByGame returns all settlements for the given game ordered by ID.
func (r *SettlementRepo) ListByGame(ctx context.Context, gameID int64) ([]domain.Settlement, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, game_id, from_tg_id, to_tg_id, amount_rub, is_paid, paid_at, is_received, received_at
		FROM settlements WHERE game_id = $1 ORDER BY id
	`, gameID)
	if err != nil {
		return nil, fmt.Errorf("list settlements: %w", err)
	}
	defer rows.Close()

	var ss []domain.Settlement
	for rows.Next() {
		var s domain.Settlement
		if err = rows.Scan(&s.ID, &s.GameID, &s.FromTgID, &s.ToTgID, &s.AmountRub, &s.IsPaid, &s.PaidAt, &s.IsReceived, &s.ReceivedAt); err != nil {
			return nil, fmt.Errorf("scan settlement: %w", err)
		}
		ss = append(ss, s)
	}
	return ss, rows.Err()
}

// MarkByPlayer marks the player's outgoing settlements as paid and incoming ones
// as received within a single transaction. Already-marked rows are left untouched,
// so repeated calls are idempotent. Returns the number of changed rows.
func (r *SettlementRepo) MarkByPlayer(ctx context.Context, gameID, tgID int64) (int64, error) {
	var changed int64
	err := r.db.InTx(ctx, func(ctx context.Context) error {
		tag, err := r.db.Exec(ctx, `
			UPDATE settlements SET is_paid = true, paid_at = now()
			WHERE game_id = $1 AND from_tg_id = $2 AND NOT is_paid
		`, gameID, tgID)
		if err != nil {
			return fmt.Errorf("mark settlements paid: %w", err)
		}
		changed += tag.RowsAffected()

		tag, err = r.db.Exec(ctx, `
			UPDATE settlements SET is_received = true, received_at = now()
			WHERE game_id = $1 AND to_tg_id = $2 AND NOT is_received
		`, gameID, tgID)
		if err != nil {
			return fmt.Errorf("mark settlements received: %w", err)
		}
		changed += tag.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return changed, nil
}

// MarkOne ставит или снимает отметку игрока tgID на одном переводе игры: отправитель —
// «оплатил», получатель — «получил». want — желаемое состояние отметки: nil — переключить,
// иначе установить (уже в нужном состоянии — SettlementAlreadyMarked/AlreadyUnmarked, без
// записи). Строка блокируется (SELECT … FOR UPDATE), поэтому одновременные нажатия
// выполняются по очереди. Перевод, отмеченный обеими сторонами, закрыт и не меняется:
// снять отметку или переключить его нельзя (SettlementClosed), а want=true на нём — успех без
// изменений. Если перевода с таким id в игре нет — ошибка, оборачивающая infrapg.ErrNoRows.
func (r *SettlementRepo) MarkOne(ctx context.Context, gameID, settlementID, tgID int64, want *bool) (domain.SettlementMark, error) {
	var res domain.SettlementMark
	err := r.db.InTx(ctx, func(ctx context.Context) error {
		var from, to int64
		var paid, received bool
		err := r.db.QueryRow(ctx, `
			SELECT from_tg_id, to_tg_id, is_paid, is_received
			FROM settlements WHERE id = $1 AND game_id = $2
			FOR UPDATE
		`, settlementID, gameID).Scan(&from, &to, &paid, &received)
		if err != nil {
			return fmt.Errorf("lock settlement: %w", err)
		}
		if from != tgID && to != tgID {
			res = domain.SettlementNotYours
			return nil
		}

		sender := from == tgID
		cur := received
		if sender {
			cur = paid
		}
		switch {
		case want != nil && *want == cur && cur:
			res = domain.SettlementAlreadyMarked
			return nil
		case want != nil && *want == cur:
			res = domain.SettlementAlreadyUnmarked
			return nil
		case paid && received:
			res = domain.SettlementClosed
			return nil
		}

		query := `UPDATE settlements
			SET is_received = $2, received_at = CASE WHEN $2 THEN now() ELSE NULL END
			WHERE id = $1`
		if sender {
			query = `UPDATE settlements
				SET is_paid = $2, paid_at = CASE WHEN $2 THEN now() ELSE NULL END
				WHERE id = $1`
		}
		if _, err := r.db.Exec(ctx, query, settlementID, !cur); err != nil {
			return fmt.Errorf("mark settlement: %w", err)
		}
		res = domain.SettlementUnmarked
		if !cur {
			res = domain.SettlementMarked
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return res, nil
}

// ListOpenByPlayer — незакрытые переводы игрока в завершённых играх: исходящие без отметки
// «оплатил» и входящие без отметки «получил».
func (r *SettlementRepo) ListOpenByPlayer(ctx context.Context, tgID int64) ([]domain.Settlement, error) {
	rows, err := r.db.Query(ctx, `
		SELECT s.id, s.game_id, s.from_tg_id, s.to_tg_id, s.amount_rub, s.is_paid, s.paid_at, s.is_received, s.received_at
		FROM settlements s
		JOIN games g ON g.id = s.game_id
		WHERE g.status = 'finished'
		  AND ((s.from_tg_id = $1 AND NOT s.is_paid) OR (s.to_tg_id = $1 AND NOT s.is_received))
		ORDER BY g.ended_at DESC, s.id
	`, tgID)
	if err != nil {
		return nil, fmt.Errorf("list open settlements: %w", err)
	}
	defer rows.Close()

	var ss []domain.Settlement
	for rows.Next() {
		var s domain.Settlement
		if err = rows.Scan(&s.ID, &s.GameID, &s.FromTgID, &s.ToTgID, &s.AmountRub, &s.IsPaid, &s.PaidAt, &s.IsReceived, &s.ReceivedAt); err != nil {
			return nil, fmt.Errorf("scan settlement: %w", err)
		}
		ss = append(ss, s)
	}
	return ss, rows.Err()
}
