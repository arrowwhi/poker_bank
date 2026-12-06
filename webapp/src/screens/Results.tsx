import { useState } from 'react';
import { api, ApiError, type Settlement } from '../api';
import { SettlementRow, who } from '../components/domain';
import { Avatar, Badge, ErrorState, ListRow, Loading, Screen, SectionHeader, useToast } from '../components/ui';
import { date, handle, netClass, plural, rub, signedRub, time } from '../lib/format';
import { useAsync } from '../lib/hooks';
import { useNav } from '../router';
import { useSession } from '../session';
import { useMainButton } from '../telegram/buttons';
import { haptic } from '../telegram/telegram';

export function Results({ id }: { id: number }) {
  const { me } = useSession();
  const meId = me.user.id;
  const nav = useNav();
  const toast = useToast();
  const g = useAsync(() => api.getGame(id), [id], 8000);
  const [busy, setBusy] = useState(false);
  const [toggling, setToggling] = useState<number | null>(null);
  const game = g.data;

  const settlements = game?.settlements ?? [];
  const closed = settlements.filter((s) => s.is_paid && s.is_received).length;
  const allClosed = settlements.length > 0 && closed === settlements.length;
  const mine = settlements.filter((s) => s.from.id === meId || s.to.id === meId);
  const myDone = mine.every((s) => (s.from.id === meId ? s.is_paid : s.is_received));

  const settle = async () => {
    if (busy || toggling !== null) return;
    setBusy(true);
    try {
      g.set(await api.settle(id));
      haptic.success();
      toast('🟢 Отмечено: вы оплатили / получили', 'success');
    } catch (e) {
      haptic.error();
      toast(e instanceof ApiError ? e.message : 'Ошибка', e instanceof ApiError && e.code === 'already_marked' ? 'info' : 'danger');
    } finally {
      setBusy(false);
    }
  };

  // Кнопка у своего незакрытого перевода: ставит или снимает свою отметку на нём одном.
  // Отправляется желаемое состояние, а не «переключить»: тап по устаревшему экрану не снимет уже поставленную отметку.
  const toggle = async (s: Settlement, marked: boolean) => {
    if (busy || toggling !== null) return;
    setToggling(s.id);
    try {
      const next = await api.setSettlementMark(id, s.id, marked);
      g.set(next);
      const upd = next.settlements?.find((x) => x.id === s.id);
      const out = upd?.from.id === meId;
      const now = upd ? (out ? upd.is_paid : upd.is_received) : marked;
      haptic.success();
      toast(now ? (out ? '🟢 Отмечено: оплачено' : '🟢 Отмечено: получено') : 'Отметка снята', now ? 'success' : 'info');
    } catch (e) {
      haptic.error();
      toast(e instanceof ApiError ? e.message : 'Ошибка', 'danger');
      g.reload();
    } finally {
      setToggling(null);
    }
  };

  const rowAction = (s: Settlement) => {
    const out = s.from.id === meId;
    if ((!out && s.to.id !== meId) || (s.is_paid && s.is_received)) return undefined;
    const marked = out ? s.is_paid : s.is_received;
    const cls = marked ? 'btn-neutral' : out ? 'btn-accent' : 'btn-soft';
    return (
      <button className={`btn btn-sm ${cls}`} disabled={toggling !== null || busy} onClick={() => toggle(s, !marked)}>
        {marked ? 'Отменить' : out ? 'Я оплатил' : 'Я получил'}
      </button>
    );
  };

  useMainButton(!game || allClosed || !settlements.length ? null :
    !mine.length ? { text: 'Вас нет в переводах', disabled: true, onClick: () => {} } :
    myDone ? { text: '🟢 Вы отметились', disabled: true, onClick: () => {} } :
    { text: '✅ Я оплатил / получил', progress: busy, disabled: toggling !== null, onClick: settle });

  if (g.error && !game) return <ErrorState error={g.error} onRetry={g.reload} />;
  if (!game) return <Loading />;

  const results = [...(game.results ?? [])].sort((a, b) => b.net_rub - a.net_rub);
  const top = results[0]?.net_rub > 0 ? results[0].user.id : null;
  const bank = results.reduce((s, r) => s + r.total_in_rub, 0);

  return (
    <Screen title={`Игра #${game.number}`} subtitle={game.chat_title}>
      <div className="felt-card">
        <h2>🏁 Игра #{game.number} завершена</h2>
        <p>
          {date(game.started_at)}, {time(game.started_at)}–{game.ended_at ? time(game.ended_at) : ''} · {results.length} {plural(results.length, 'игрок', 'игрока', 'игроков')} · банк {rub(bank)} · дилер {handle(game.dealer)}
        </p>
      </div>

      {game.bank_delta_rub !== 0 && (
        <div className="banner banner-warning">
          <b>⚠️ Завершено с расхождением {signedRub(game.bank_delta_rub)}</b>
          {game.bank_delta_rub > 0 ? 'Долги проигравших пропорционально уменьшены.' : 'Выигрыши победителей пропорционально уменьшены.'}
        </div>
      )}

      {allClosed && <div className="banner banner-success"><b>✅ Все расчёты закрыты</b>Все переводы оплачены и получены.</div>}

      <SectionHeader title="Переводы" right={settlements.length ? `закрыто ${closed} из ${settlements.length}` : ''} />
      {settlements.length ? (
        <div className="card flush">
          {settlements.map((s, i) => <SettlementRow key={s.id} s={s} meId={meId} num={i + 1} action={rowAction(s)} />)}
        </div>
      ) : <div className="hint center">Переводы не нужны — все при своих</div>}
      {!allClosed && settlements.length > 0 && (
        <div className="hint" style={{ fontSize: 13, padding: '0 4px' }}>🟢 у отправителя — «оплатил», у получателя — «получил». Отметьте свой перевод кнопкой в строке (до закрытия перевода отметку можно отменить) или все свои сразу кнопкой внизу.</div>
      )}

      <SectionHeader title="Результаты" right={`${results.length} ${plural(results.length, 'игрок', 'игрока', 'игроков')}`} />
      <div className="card flush" style={{ ['--sep-left' as string]: '68px' }}>
        {results.map((r) => (
          <ListRow key={r.user.id} left={<Avatar user={r.user} />} title={who(r.user, meId)}
            onClick={() => nav.push({ name: 'profile', userId: r.user.id === meId ? undefined : r.user.id, chatId: game.chat_id })}
            sub={`внёс ${rub(r.total_in_rub)} · вынес ${rub(r.total_out_rub)}`}
            right={<>
              <span className={`amount tabular ${netClass(r.net_rub)}`}>{signedRub(r.net_rub)}</span>
              {r.user.id === top ? <Badge tone="dealer">🏆 Топ</Badge> : r.user.id === meId ? <Badge tone="accent">Вы</Badge> : null}
            </>} />
        ))}
      </div>
    </Screen>
  );
}
