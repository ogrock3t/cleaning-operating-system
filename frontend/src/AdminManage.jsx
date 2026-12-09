import {useEffect, useId, useRef, useState} from "react";
import {request} from "./staffApi";
import {AdminPagination} from "./AdminPagination";
import styles from "./admin.module.css";

export async function allPages(path) {
  const items = [];
  let offset = 0;
  do {
    const page = await request(`${path}${path.includes("?") ? "&" : "?"}limit=100&offset=${offset}`);
    items.push(...page.items);
    offset = page.next_offset;
  } while (offset !== null);
  return items;
}

export function Modal({title, close, children}) {
  const ref = useRef(null);
  useEffect(() => { if (!ref.current.open) ref.current.showModal(); }, []);
  return <dialog ref={ref} className={styles.dialog} onClose={close} aria-label={title}>
    <div className={styles.detailHeading}><h2>{title}</h2><button className={styles.iconButton} type="button" aria-label="Закрыть" onClick={() => ref.current.close()}>×</button></div>
    <div className={styles.detailBody}>{children}</div>
  </dialog>;
}
const weekdays = ["Понедельник", "Вторник", "Среда", "Четверг", "Пятница", "Суббота", "Воскресенье"];
const defaultHours = weekdays.map((_, i) => ({weekday: i + 1, opens_at: "00:00", closes_at: "24:00"}));
const titles = {buildings: "Корпус", locations: "Помещение", users: "Учётная запись", password: "Новый пароль", qr: "Замена QR-кода"};
function AccessHelp() {
  const [open, setOpen] = useState(false);
  const wrapper = useRef(null);
  const id = useId();
  useEffect(() => {
    if (!open) return;
    function dismiss(event) {if (!wrapper.current?.contains(event.target)) setOpen(false);}
    document.addEventListener("pointerdown", dismiss);
    return () => document.removeEventListener("pointerdown", dismiss);
  }, [open]);
  return <span ref={wrapper} className={styles.accessHelp}
    onMouseEnter={() => setOpen(true)} onMouseLeave={() => setOpen(false)}
    onFocus={() => setOpen(true)} onBlur={event => {if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false);}}
    onKeyDown={event => {if (event.key === "Escape" && open) {event.stopPropagation(); setOpen(false);}}}>
    <button type="button" className={styles.accessHelpButton} aria-label="Что означает доступ к аккаунту"
      aria-describedby={open ? id : undefined} onClick={() => setOpen(true)}><span aria-hidden="true">i</span></button>
    {open && <span id={id} role="tooltip" className={styles.accessTooltip}>
      Если доступ включён, сотрудник может войти и работать. Если выключен — вход запрещён, а текущие сессии завершаются.
      Аккаунт и история работы сохраняются. Этот переключатель не заменяет выход на смену.
    </span>}
  </span>;
}
function Editor({editor, catalog, session, close, saved}) {
  const {kind, item} = editor;
  const [hours, setHours] = useState(item?.weekly_hours || defaultHours);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const scoped = Boolean(session.user.building_id);
  async function submit(event) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const field = (name) => String(form.get(name) || "").trim();
    setPending(true); setError("");
    try {
      let path = `/admin/${kind}${item?.id ? `/${item.id}` : ""}`, method = item?.id ? "PUT" : "POST", data;
      if (kind === "buildings") data = {name: field("name"), time_zone: field("time_zone"), weekly_hours: hours};
      if (kind === "locations") data = {floor: field("floor"), room: field("room"), ...(!item && {building_id: field("building_id")})};
      if (kind === "users") data = {name: field("name"), role: field("role"), building_id: field("building_id") || null, active: form.has("active"), ...(!item && {login: field("login"), password: String(form.get("password") || "")})};
      if (kind === "password") {path = `/admin/users/${item.id}/password`; method = "PUT"; data = {password: String(form.get("password") || "")};}
      if (kind === "qr") {path = `/admin/locations/${item.id}/qr`; method = "POST";}
      await request(path, {method, data, csrf: session.csrf_token});
      saved(); close();
    } catch (e) {setError(e.message);} finally {setPending(false);}
  }
  const buildingSelect = <label>Корпус<select name="building_id" defaultValue={item?.building_id || session.user.building_id || catalog.buildings[0]?.id || ""} required={kind === "locations" || scoped}>
    {!scoped && kind === "users" && <option value="">Все корпуса — только для администратора</option>}
    {catalog.buildings.map(b => <option key={b.id} value={b.id}>{b.name}</option>)}
  </select></label>;
  return <Modal title={`${item && !["qr", "password"].includes(kind) ? "Изменить: " : ""}${titles[kind]}`} close={close}>
    <form className={styles.manageForm} onSubmit={submit}>
      <fieldset disabled={pending}>
        {kind === "buildings" && <>
          <label>Название<input name="name" defaultValue={item?.name} required maxLength={200} /></label>
          <label>Часовой пояс<input name="time_zone" defaultValue={item?.time_zone || "Europe/Moscow"} required placeholder="Europe/Moscow" /></label>
          <h3>Часы работы корпуса</h3><p className={styles.hint}>Время местное. Закрытый день не добавляйте. Для круглосуточной работы укажите 00:00–24:00.</p>
          {hours.map((h, i) => <div className={styles.hourRow} key={i}>
            <select aria-label={`День ${i + 1}`} value={h.weekday} onChange={e => setHours(hours.map((v, j) => i === j ? {...v, weekday: Number(e.target.value)} : v))}>{weekdays.map((d, j) => <option key={d} value={j + 1}>{d}</option>)}</select>
            <input aria-label={`Открытие ${i + 1}`} value={h.opens_at} pattern="([01][0-9]|2[0-3]):[0-5][0-9]" required onChange={e => setHours(hours.map((v, j) => i === j ? {...v, opens_at: e.target.value} : v))} />
            <span>–</span><input aria-label={`Закрытие ${i + 1}`} value={h.closes_at} pattern="(([01][0-9]|2[0-3]):[0-5][0-9]|24:00)" required onChange={e => setHours(hours.map((v, j) => i === j ? {...v, closes_at: e.target.value} : v))} />
            <button type="button" className={styles.iconButton} aria-label={`Удалить интервал ${i + 1}`} disabled={hours.length === 1} onClick={() => setHours(hours.filter((_, j) => i !== j))}>×</button>
          </div>)}
          <button type="button" className={styles.button} onClick={() => setHours([...hours, {weekday: 1, opens_at: "09:00", closes_at: "18:00"}])}>Добавить интервал</button>
        </>}
        {kind === "locations" && <>{!item && buildingSelect}<label>Этаж<input name="floor" defaultValue={item?.floor || "1"} required maxLength={100}/></label><label>Помещение<input name="room" defaultValue={item?.room} placeholder="Туалет женский" required maxLength={100}/></label></>}
        {kind === "users" && <>
          <label>Имя сотрудника<input name="name" defaultValue={item?.name} required maxLength={200}/></label>
          {!item && <><label>Логин<input name="login" autoComplete="off" required maxLength={64}/></label><label>Пароль<input name="password" type="password" autoComplete="new-password" required minLength={4} maxLength={128}/></label></>}
          <label>Роль<select name="role" defaultValue={item?.role || "WORKER"}><option value="WORKER">Сотрудник уборки</option>{!scoped && <option value="ADMIN">Администратор</option>}</select></label>
          {buildingSelect}<div className={styles.accountAccess}>
            <label className={styles.checkLabel}><input name="active" type="checkbox" defaultChecked={item ? item.active : true}/>Доступ к аккаунту включён</label>
            <AccessHelp/>
          </div>
          {item && <p className={styles.hint}>Перед отключением доступа или переносом сотрудника попросите его выйти со смены. Текущую задачу сначала переназначьте или верните в очередь.</p>}
        </>}
        {kind === "password" && <><p>Новый пароль для {item.name}. Действующие сессии сотрудника будут завершены.</p><label>Пароль<input name="password" type="password" autoComplete="new-password" required minLength={4} maxLength={128}/></label></>}
        {kind === "qr" && <p>Заменить QR-код помещения «{item.room}»? Старая ссылка перестанет принимать заявки. После замены скачайте и разместите новый код.</p>}
      </fieldset>
      {error && <p className={styles.error} role="alert">{error}</p>}
      <div className={styles.actionRow}><button className={`${styles.button} ${styles.primary}`} disabled={pending}>{pending ? "Сохраняем…" : kind === "qr" ? "Заменить QR-код" : "Сохранить"}</button><button type="button" className={styles.button} disabled={pending} onClick={close}>Закрыть</button></div>
    </form>
  </Modal>;
}

export function AdminManage({section, session, saved}) {
  const [catalog, setCatalog] = useState(null);
  const [error, setError] = useState("");
  const [editor, setEditor] = useState(null);
  const [search, setSearch] = useState("");
  const [building, setBuilding] = useState("");
  const [revision, setRevision] = useState(0);
  const [directoryPage, setDirectoryPage] = useState(0);
  useEffect(() => {
    let live = true;
    Promise.all(["buildings", "locations", "users"].map(r => allPages(`/admin/${r}`))).then(([buildings, locations, users]) => {
      if (live) {setCatalog({buildings, locations: locations.map(l => ({...l.address, qr_url: l.qr_url})), users}); setError("");}
    }).catch(e => {if (live) setError(e.message);});
    return () => {live = false;};
  }, [revision]);
  const kind = {staff: "users", rooms: "locations", buildings: "buildings"}[section];
  if (!catalog) return <p role={error ? "alert" : "status"} className={error ? styles.error : styles.empty}>{error || "Загружаем справочники…"}</p>;
  const names = new Map(catalog.buildings.map(b => [b.id, b.name]));
  const items = (catalog[kind] || []).filter(item => (!building || (item.building_id || item.id) === building) && JSON.stringify(item).toLocaleLowerCase("ru").includes(search.toLocaleLowerCase("ru")));
  const pageSize = 10;
  const pages = Math.max(1, Math.ceil(items.length / pageSize));
  const currentPage = Math.min(directoryPage, pages - 1);
  const visibleItems = kind !== "buildings" ? items.slice(currentPage * pageSize, (currentPage + 1) * pageSize) : items;
  const canEditUser = u => !session.user.building_id || u.role === "WORKER";
  const canAdd = kind !== "buildings" || !session.user.building_id;
  const refresh = () => {setRevision(v => v + 1); saved();};
  if (section === "settings") return <>
    <section className={`${styles.card} ${styles.settingsCreate}`}>
      <h2>Добавление данных</h2>
      <p className={styles.hint}>Создайте сотрудника, корпус или помещение. Для сотрудника и помещения выберите корпус.</p>
      <div className={styles.actionRow}>
        <button type="button" className={`${styles.button} ${styles.primary}`} disabled={!catalog.buildings.length} onClick={() => setEditor({kind: "users"})}>Добавить сотрудника</button>
        <button type="button" className={styles.button} disabled={Boolean(session.user.building_id)} onClick={() => setEditor({kind: "buildings"})}>Добавить корпус</button>
        <button type="button" className={styles.button} disabled={!catalog.buildings.length} onClick={() => setEditor({kind: "locations"})}>Добавить помещение корпуса</button>
      </div>
      {session.user.building_id && <p className={styles.hint}>Вы можете добавлять сотрудников и помещения своего корпуса. Новые корпуса создаёт общий администратор.</p>}
      {!catalog.buildings.length && <p className={styles.hint}>Сначала добавьте корпус, затем его сотрудников и помещения.</p>}
      {error && <p className={styles.error} role="alert">{error}</p>}
    </section>
    {editor && <Editor editor={editor} catalog={catalog} session={session} close={() => setEditor(null)} saved={refresh}/>}
  </>;

  return <div className={kind !== "buildings" ? styles.roomsDirectory : undefined}>
    <div className={styles.manageToolbar}>
      <input type="search" aria-label="Поиск в справочнике" placeholder="Поиск по названию или имени" value={search} onChange={e => {setSearch(e.target.value); setDirectoryPage(0);}}/>
      <select aria-label="Фильтр по корпусу" value={building} onChange={e => {setBuilding(e.target.value); setDirectoryPage(0);}}><option value="">Все доступные корпуса</option>{catalog.buildings.map(b => <option key={b.id} value={b.id}>{b.name}</option>)}</select>
      {canAdd && <button className={`${styles.button} ${styles.primary}`} onClick={() => setEditor({kind})}>Добавить {kind === "users" ? "сотрудника" : kind === "locations" ? "помещение" : "корпус"}</button>}
      <button className={styles.button} onClick={refresh}>Обновить</button>
    </div>
    {error && <p className={styles.error} role="alert">{error}</p>}
    {kind === "buildings" && <div className={styles.managementCards}>{items.map(b => <section key={b.id} className={styles.card}><h2>{b.name}</h2><p className={styles.hint}>{b.time_zone}</p><dl className={styles.details}>{b.weekly_hours.map((h, i) => <div key={i}><dt>{weekdays[h.weekday - 1]}</dt><dd>{h.opens_at}–{h.closes_at}</dd></div>)}</dl><button className={styles.button} onClick={() => setEditor({kind, item: b})}>Изменить корпус и расписание</button></section>)}</div>}
    {kind !== "buildings" && <div className={`${styles.tableFrame} ${styles.roomsFrame}`}><table className={`${styles.table} ${kind === "locations" ? styles.roomsTable : styles.staffTable}`} aria-label={section === "staff" ? "Учётные записи" : "Помещения"}>
      <thead><tr>{(kind === "users" ? ["Имя и логин", "Корпус", "Роль", "Доступ", "Действия"] : ["Помещение", "Корпус", "Этаж", "Форма заявки", "QR-код", "Табличка", "Действия"]).map(h => <th key={h}>{h}</th>)}</tr></thead>
      <tbody>{visibleItems.map(item => <tr key={item.id}>
        {kind === "users" && <><td><strong>{item.name}</strong><br/>{item.login}</td><td data-label="Корпус">{names.get(item.building_id) || "Все корпуса"}</td><td data-label="Роль">{item.role === "ADMIN" ? "Администратор" : "Уборка"}</td><td data-label="Доступ"><span className={`${styles.pill} ${item.active ? styles.green : styles.neutral}`}>{item.active ? "Включён" : "Отключён"}</span></td><td>{canEditUser(item) && <div className={styles.actionRow}><button className={styles.button} onClick={() => setEditor({kind, item})}>Изменить</button><button className={styles.button} onClick={() => setEditor({kind: "password", item})}>Новый пароль</button></div>}</td></>}
        {kind === "locations" && <><td>{item.room}</td><td>{names.get(item.building_id)}</td><td>{item.floor}</td><td><a href={item.qr_url} target="_blank" rel="noreferrer">Форма</a></td><td><a href={`/api/v1/admin/locations/${item.id}/qr`}>Скачать QR</a></td><td><a href={`/api/v1/admin/locations/${item.id}/sign`} target="_blank" rel="noreferrer">Табличка для печати</a></td><td><div className={styles.actionRow}><button className={styles.button} onClick={() => setEditor({kind, item})}>Изменить</button><button className={styles.button} onClick={() => setEditor({kind: "qr", item})}>Заменить QR</button></div></td></>}
      </tr>)}
      {items.length > 0 && Array.from({length: pageSize - visibleItems.length}, (_, i) => <tr className={styles.placeholderRow} key={`empty-room-${i}`} aria-hidden="true"><td colSpan={kind === "users" ? 5 : 7}/></tr>)}
      </tbody>
    </table>{!items.length && <p className={styles.empty}>Записей пока нет. Измените поиск или добавьте новую запись.</p>}</div>}
    {kind !== "buildings" && <AdminPagination page={currentPage + 1} pages={pages} total={items.length}
      start={currentPage * pageSize + 1} end={currentPage * pageSize + visibleItems.length}
      label={kind === "users" ? "сотрудников" : "помещений"}
      onChange={page => setDirectoryPage(page - 1)}/>}
    {editor && <Editor editor={editor} catalog={catalog} session={session} close={() => setEditor(null)} saved={refresh}/>}
  </div>;
}
