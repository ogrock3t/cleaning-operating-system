import {useEffect, useState} from "react";
import {Modal, allPages} from "./AdminManage";
import {request} from "./staffApi";
import {problems} from "./AdminFilters";
import styles from "./admin.module.css";
const statusNames = {CREATED: "Новая", ASSIGNED: "Назначена", ACCEPTED: "Принята", IN_PROGRESS: "В работе", COMPLETED: "Завершена", CANCELLED: "Отменена"};
const reasons = {CANDIDATES_EXHAUSTED: "Нет доступных сотрудников", WORKER_ISSUE: "Сотрудник сообщил о проблеме", SHIFT_ENDED_WITH_TASK: "Смена исполнителя завершилась"};
const priorities = {CRITICAL: "Критический", HIGH: "Высокий", MEDIUM: "Средний", STANDARD: "Обычный"};
const events = {CREATED: "Заявка создана", REPORT_ADDED: "Добавлено обращение", ASSIGNED: "Назначен исполнитель", REASSIGNED: "Исполнитель заменён", ACCEPTED: "Задача принята", REQUEUED: "Возвращена в очередь", STARTED: "Начата уборка", COMPLETED: "Уборка выполнена", CANCELLED: "Заявка отменена", OVERDUE: "Заявка просрочена", ATTENTION_RAISED: "Требуется решение", PRIORITY_CHANGED: "Изменён приоритет", MERGED: "Объединена с другой заявкой", REPORTS_MERGED: "Обращения объединены"};
const stamp = value => new Date(value).toLocaleString("ru", {timeZone: "Europe/Moscow", dateStyle: "short", timeStyle: "short"});
export function AdminTaskDetails({selected, session, close, saved}) {
  const [task, setTask] = useState(null);
  const [history, setHistory] = useState([]);
  const [action, setAction] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let live = true;
    Promise.all([request(`/admin/tasks/${selected.id}`), allPages(`/admin/tasks/${selected.id}/history`)]).then(([t, h]) => {
      if (live) {setTask(t); setHistory(h);}
    }).catch(e => {if (live) setError(e.message);});
    return () => {live = false;};
  }, [selected.id, revision]);
  async function submit(event) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const data = {action, expected_version: task.version};
    if (["REQUEUE", "CANCEL"].includes(action)) data.reason = fields.get("reason").trim();
    if (action === "SET_PRIORITY") data.priority = fields.get("priority");
    setPending(true); setError("");
    try {
      const result = await request(`/admin/tasks/${task.id}/actions`, {method: "POST", data, csrf: session.csrf_token});
      setTask(result); setAction(""); setRevision(v => v + 1); saved();
    } catch (e) {setError(e.message); if (e.status === 409) setRevision(v => v + 1);}
    finally {setPending(false);}
  }
  const active = task && !["COMPLETED", "CANCELLED"].includes(task.status);
  return <Modal title={`Заявка №${selected.number}`} close={close}>
    {!task && !error && <p role="status">Загружаем карточку…</p>}
    {error && <p className={styles.error} role="alert">{error}</p>}
    {task && <>
      <span className={`${styles.pill} ${styles.green}`}>{statusNames[task.status]}</span>
      {task.attention_reasons?.length > 0 && <ul className={styles.attention}>{task.attention_reasons.map(r => <li key={r}>{reasons[r] || r}</li>)}</ul>}
      <dl className={styles.details}>
        <div><dt>Помещение</dt><dd>{task.building} · Этаж {task.floor} · {task.room}</dd></div>
        <div><dt>Проблемы</dt><dd>{task.problem_types.map(p => problems[p] || p).join(", ")}</dd></div>
        <div><dt>Приоритет</dt><dd>{priorities[task.priority]}</dd></div>
        <div><dt>Исполнитель</dt><dd>{task.worker_name || "Не назначен"}</dd></div>
        <div><dt>Создана</dt><dd>{stamp(task.created_at)}</dd></div>
        <div><dt>Обращений</dt><dd>{task.report_count}</dd></div>
      </dl>
      <div className={styles.comment}><strong>Комментарии</strong><p>{task.comment || "Нет комментариев"}</p></div>
      {active && <section className={styles.taskControls}>
        <h3>Действия с заявкой</h3>
        <div className={styles.actionRow}>
          <button type="button" className={styles.button} disabled={pending} onClick={() => setAction("REQUEUE")}>Вернуть в очередь</button>
          <button type="button" className={styles.button} disabled={pending} onClick={() => setAction("SET_PRIORITY")}>Изменить приоритет</button>
          <button type="button" className={`${styles.button} ${styles.danger}`} disabled={pending} onClick={() => setAction("CANCEL")}>Отменить заявку</button>
        </div>
        {action && <form key={action} className={styles.manageForm} onSubmit={submit}>
          <fieldset disabled={pending}>
            {action === "SET_PRIORITY" && <label>Приоритет<select name="priority" defaultValue={task.priority}>{Object.entries(priorities).map(([v, n]) => <option value={v} key={v}>{n}</option>)}</select></label>}
            {["REQUEUE", "CANCEL"].includes(action) && <label>Причина<textarea name="reason" required maxLength={500} rows={3} placeholder="Кратко опишите причину решения"/></label>}
            {action === "CANCEL" && <p className={styles.hint}>Заявка будет закрыта, текущее назначение снято. История и обращения сохранятся.</p>}
          </fieldset>
          <div className={styles.actionRow}><button className={`${styles.button} ${styles.primary}`} disabled={pending}>{pending ? "Сохраняем…" : "Подтвердить"}</button><button type="button" className={styles.button} disabled={pending} onClick={() => setAction("")}>Назад</button></div>
        </form>}
      </section>}
      <section className={styles.history}><h3>Журнал заявки</h3><button className={styles.button} disabled={pending} onClick={() => {setError(""); setRevision(v => v + 1);}}>Обновить карточку</button>
        <ol>{history.map(entry => <li key={entry.id}><strong>{events[entry.kind] || entry.kind}</strong><span>{stamp(entry.occurred_at)} · {entry.actor_name || (entry.actor_type === "PUBLIC" ? "Посетитель" : "Система")}</span>{entry.old_status && entry.old_status !== entry.new_status && <span>{statusNames[entry.old_status]} → {statusNames[entry.new_status]}</span>}{entry.reason && <p>{entry.reason}</p>}</li>)}</ol>
      </section>
    </>}
  </Modal>;
}
