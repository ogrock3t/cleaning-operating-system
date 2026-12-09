import {useEffect, useRef, useState} from "react";
import {Buildings, problems, Search} from "./AdminFilters";
import {AdminStatistics} from "./AdminOverview";
import {AdminManage, allPages} from "./AdminManage";
import {AdminTaskDetails} from "./AdminTaskDetails";
import {Brand} from "./Brand";
import {AdminPagination} from "./AdminPagination";
import {request} from "./staffApi";
import styles from "./admin.module.css";

const sections = [
  ["tasks", "Заявки", "tasks"], ["staff", "Сотрудники", "staff"], ["rooms", "Помещения", "rooms"],
  ["buildings", "Корпуса", "rooms"], ["statistics", "Статистика", "statistics"], ["settings", "Настройки", "settings"],
];
const tabs = [["all", "Все", "total"], ["active", "Активные", "active"], ["overdue", "Просроченные", "overdue"], ["attention", "Требуют решения", "attention"]];
const states = {
  CREATED: ["Новая", "neutral"], ASSIGNED: ["Назначена", "blue"], ACCEPTED: ["Принята", "blue"],
  IN_PROGRESS: ["В работе", "amber"], COMPLETED: ["Завершена", "green"], CANCELLED: ["Отменена", "neutral"],
};
const paths = {
  tasks: "M8 5H5v16h14V5h-3 M8 3h8v4H8z M8 14l2.5 2.5L16 11",
  staff: "M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2 M13 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0 M22 21v-2a4 4 0 0 0-3-4 M16 3a4 4 0 0 1 0 8",
  rooms: "M6 3h8l4 4v14H6z M14 3v5h4 M9 12h6 M9 16h6",
  statistics: "M4 13h3v7H4z M10 8h3v12h-3z M16 3h3v17h-3z",
  settings: "M10 3h4l.5 3 2 .9 2.6-1.6 2 3.4-2.1 2v2.6l2.1 2-2 3.4-2.6-1.6-2 .9-.5 3h-4l-.5-3-2-.9-2.6 1.6-2-3.4 2.1-2v-2.6l-2.1-2 2-3.4 2.6 1.6 2-.9z M15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0",
};
const notices = {
  TASK_OVERDUE: "Просроченная заявка", CANDIDATES_EXHAUSTED: "Нет доступных сотрудников",
  SHIFT_ENDED_WITH_TASK: "Смена закончена с активной задачей", WORKER_ISSUE: "Проблема с выполнением",
  ASSIGNMENT_OFFERED: "Новое назначение",
};
const timeFormat = new Intl.DateTimeFormat("ru", {timeZone: "Europe/Moscow", hour: "2-digit", minute: "2-digit"});
const dateFormat = new Intl.DateTimeFormat("ru", {timeZone: "Europe/Moscow", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit"});
const dayFormat = new Intl.DateTimeFormat("en-CA", {timeZone: "Europe/Moscow", dateStyle: "short"});
const pageSize = 10;

function stamp(value, compact = false) {
  const date = new Date(value);
  return (compact && dayFormat.format(date) === dayFormat.format(new Date()) ? timeFormat : dateFormat).format(date);
}

function Icon({name}) {
  return <svg className={styles.icon} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.65"
    strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>;
}

function Status({value}) {
  const [label, tone] = states[value] || [value, "neutral"];
  return <span className={`${styles.pill} ${styles[tone]}`}>{label}</span>;
}

function address(task) {
  return `${task.building} · Этаж ${task.floor} · ${task.room}`;
}

function TaskTable({items, select, sort, toggleSort, refreshing}) {
  return <div className={`${styles.tableFrame} ${styles.tasksFrame}`} style={{"--task-page-size": pageSize}} aria-busy={refreshing}>
    <table className={`${styles.table} ${styles.tasksTable}`} role="table" aria-label="Список заявок">
      <thead><tr>
        <th scope="col">№</th><th scope="col">Помещение</th><th scope="col">Тип проблемы</th>
        <th scope="col">Статус</th><th scope="col">Назначен</th>
        <th scope="col" aria-sort={sort === "newest" ? "descending" : "ascending"}>
          <button type="button" className={styles.sort} onClick={toggleSort}>Создана {sort === "newest" ? "↓" : "↑"}</button>
        </th>
      </tr></thead>
      <tbody>{items.map((task) => <tr key={task.number}>
        <td className={styles.number}>
          <button type="button" onClick={() => select(task)} aria-label={`Открыть заявку №${task.number}`}>{task.number}</button>
        </td>
        <td className={styles.location}>{address(task)}</td>
        <td className={styles.problem}>{(task.problem_types || [task.problem_type]).map(type => problems[type] || type).join(", ")}</td>
        <td className={styles.taskStatus}>
          <div className={styles.taskBadges}>
            <Status value={task.status}/>
            {task.attention_reasons?.length > 0 && <span className={`${styles.pill} ${styles.amber}`}>Требует решения</span>}
          </div>
        </td>
        <td className={styles.assignee}>{task.worker_name || "—"}</td>
        <td className={styles.sent}><time dateTime={task.created_at}>{stamp(task.created_at, true)}</time></td>
      </tr>)}
      {Array.from({length: Math.max(0, pageSize - items.length)}, (_, index) => <tr key={`empty-${index}`} className={styles.placeholderRow} aria-hidden="true"><td colSpan={6}/></tr>)}
      </tbody>
    </table>
  </div>;
}

export function Admin() {
  const [session, setSession] = useState(null);
  const [section, setSection] = useState(() => {
    try {
      const saved = sessionStorage.getItem("cleanops.admin.section");
      return [...sections.map(([key]) => key), "notifications"].includes(saved) ? saved : "tasks";
    } catch {return "tasks";}
  });
  useEffect(() => {
    try {sessionStorage.setItem("cleanops.admin.section", section);} catch {}
  }, [section]);
  const [status, setStatus] = useState("all");
  const [period, setPeriod] = useState("all");
  const [location, setLocation] = useState("");
  const [building, setBuilding] = useState("");
  const [problem, setProblem] = useState("");
  const [sort, setSort] = useState("newest");
  const [offset, setOffset] = useState(0);
  const [dashboard, setDashboard] = useState(null);
  const [overview, setOverview] = useState(null);
  const [days, setDays] = useState(7);
  const [statsBuilding, setStatsBuilding] = useState("");
  const [statsBuildings, setStatsBuildings] = useState([]);
  const [inbox, setInbox] = useState(null);
  const [selected, setSelected] = useState(null);
  const [taskError, setTaskError] = useState("");
  const [overviewError, setOverviewError] = useState("");
  const [accountError, setAccountError] = useState("");
  const [pending, setPending] = useState(false);
  const [reload, setReload] = useState(0);

  const filters = new URLSearchParams({status, period, location, building_id: building, problem_type: problem, sort, offset: String(offset)}).toString();

  useEffect(() => {
    document.title = "Панель администратора | CleanOps";
    const controller = new AbortController();
    request("/session", {signal: controller.signal}).then(setSession).catch((err) => {
      if (controller.signal.aborted) return;
      if (err.status === 401) window.location.replace("/login");
      else setAccountError("Не удалось открыть кабинет.");
    });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (section !== "tasks" && section !== "notifications") return;
    const controller = new AbortController();
    const refresh = async () => {
      if (document.visibilityState === "hidden") return;
      try {
        if (section === "tasks") {
          const result = await request(`/admin/dashboard?${filters}`, {signal: controller.signal});
          if (controller.signal.aborted) return;
          if (!result.items.length && offset > 0) setOffset(Math.max(0, Math.ceil(result.matched / pageSize) - 1) * pageSize);
          setDashboard({filters, ...result});
        } else {
          const result = await request("/notifications?limit=25", {signal: controller.signal});
          if (controller.signal.aborted) return;
          setInbox(result.items);
        }
        setTaskError("");
      } catch (err) {
        if (controller.signal.aborted) return;
        if (err.status === 401) window.location.replace("/login");
        else setTaskError(err.message || "Не удалось обновить данные.");
      }
    };
    const debounce = window.setTimeout(refresh, 150);
    const interval = window.setInterval(refresh, 7000);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      controller.abort();
      window.clearTimeout(debounce);
      window.clearInterval(interval);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [section, filters, offset, reload]);

  useEffect(() => {
    if (section !== "statistics" || !session) return;
    let live = true;
    allPages("/admin/buildings").then(items => {if (live) setStatsBuildings(items);}).catch(err => {if (live) setOverviewError(err.message);});
    return () => {live = false;};
  }, [section, session?.user.id, reload]);

  useEffect(() => {
    if (section === "settings" || section === "notifications") return;
    const controller = new AbortController();
    const refresh = async () => {
      if (document.visibilityState === "hidden") return;
      try {
        const result = await request(`/admin/overview?days=${days}&building_id=${section === "statistics" ? statsBuilding : ""}`, {signal: controller.signal});
        if (controller.signal.aborted) return;
        setOverview({days, statsBuilding: section === "statistics" ? statsBuilding : "", ...result});
        setOverviewError("");
      } catch (err) {
        if (controller.signal.aborted) return;
        if (err.status === 401) window.location.replace("/login");
        else setOverviewError(err.message || "Не удалось обновить данные.");
      }
    };
    refresh();
    const interval = window.setInterval(refresh, 15000);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      controller.abort();
      window.clearInterval(interval);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [days, section, reload, statsBuilding]);

  function filter(set, value) {
    set(value);
    setOffset(0);
  }

  async function mutate(path, method) {
    setPending(true);
    try {
      await request(path, {method, csrf: session.csrf_token});
      if (path === "/session") window.location.replace("/login");
      else setReload((value) => value + 1);
    } catch (err) {
      if (err.status === 401) window.location.replace("/login");
      else setAccountError(err.message || "Не удалось выполнить действие.");
    } finally {
      setPending(false);
    }
  }

  const current = dashboard;
  const refreshing = Boolean(current && current.filters !== filters);
  const visibleOffset = current ? Number(new URLSearchParams(current.filters).get("offset") || 0) : offset;
  const visiblePage = Math.floor(visibleOffset / pageSize) + 1;
  const totalPages = Math.max(1, Math.ceil((current?.matched || 0) / pageSize));
  const title = sections.find(([key]) => key === section)?.[1] || "Уведомления";
  const error = accountError || (section === "tasks" ? taskError || overviewError
    : section === "notifications" ? taskError : section === "settings" ? "" : overviewError);

  return <div className={styles.layout}>
    <aside className={styles.sidebar}>
      <a className={styles.brandLink} href="/admin"><Brand /></a>
      <nav className={styles.nav} aria-label="Панель администратора">
        {sections.map(([key, label, icon]) => <button key={key} type="button"
          aria-current={section === key ? "page" : undefined} onClick={() => setSection(key)}>
          <Icon name={icon} /><span>{label}</span>
          {key === "tasks" && dashboard?.counts.active > 0 && <span className={styles.navCount}>{dashboard.counts.active}</span>}
        </button>)}
      </nav>
      <details className={styles.account}>
        <summary><span className={styles.avatar}>АД</span><span>{session?.user.name || "Администратор"}</span><span aria-hidden="true">⌄</span></summary>
        <div className={styles.accountMenu}>
          <button type="button" onClick={() => setSection("notifications")}>Уведомления</button>
          <button type="button" onClick={() => mutate("/session", "DELETE")} disabled={!session || pending}>Выйти</button>
        </div>
      </details>
    </aside>

    <main className={`${styles.main} ${section === "tasks" ? styles.tasksMain : ["rooms", "staff"].includes(section) ? styles.roomsMain : ""}`}>
      <header className={styles.header}>
        <h1>{title}</h1>
        {section === "statistics" && <div className={styles.actionRow}>
          <Buildings items={statsBuildings} value={statsBuilding} onChange={setStatsBuilding}/><select aria-label="Период статистики" value={days}
          onChange={(event) => setDays(Number(event.target.value))}>
          <option value={1}>Сегодня</option><option value={7}>Последние 7 дней</option><option value={30}>Последние 30 дней</option>
        </select></div>}
      </header>
      {error && <p className={styles.error} role="alert">{error}</p>}
      {section === "tasks" && <>
        <div className={styles.tabs} role="group" aria-label="Статус заявки">
          {tabs.map(([value, label, counter]) => <button key={value} aria-pressed={status === value}
            type="button" onClick={() => filter(setStatus, value)}>
            {label}{dashboard && <span>{dashboard.counts[counter]}</span>}
          </button>)}
        </div>
        <div className={styles.filters}>
          <Search label="Поиск по номеру или помещению" value={location} onChange={(value) => filter(setLocation, value)} />
          <Buildings items={overview?.buildings || []} value={building} onChange={(value) => filter(setBuilding, value)} />
          <select aria-label="Тип проблемы" value={problem} onChange={(event) => filter(setProblem, event.target.value)}>
            <option value="">Все типы</option>
            {Object.entries(problems).map(([key, label]) => <option value={key} key={key}>{label}</option>)}
          </select>
          <select aria-label="Период" value={period} onChange={(event) => filter(setPeriod, event.target.value)}>
            <option value="all">За всё время</option><option value="today">Сегодня</option><option value="week">За 7 дней</option>
          </select>
        </div>
        {current?.items.length ? <>
          <TaskTable items={current.items} refreshing={refreshing} select={setSelected} sort={sort} toggleSort={() => filter(setSort, sort === "newest" ? "oldest" : "newest")} />
          <AdminPagination page={visiblePage} pages={totalPages} total={current.matched}
            start={visibleOffset + 1} end={visibleOffset + current.items.length} label="заявок"
            disabled={refreshing || offset !== visibleOffset}
            onChange={page => setOffset((page - 1) * pageSize)}/>
        </> : !taskError && <p className={styles.empty} role="status">{current ? "По этим фильтрам заявок нет." : "Загружаем заявки…"}</p>}
      </>}
      {["staff", "rooms", "buildings", "settings"].includes(section) && session && <AdminManage key={section} section={section} session={session} saved={() => setReload(v => v + 1)}/>}
      {section === "statistics" && (overview?.days === days && overview?.statsBuilding === statsBuilding ? <AdminStatistics statistics={overview.statistics} />
        : !overviewError && <p className={styles.empty} role="status">Загружаем статистику…</p>)}
      {section === "settings" && session && <section className={styles.card}>
        <h2>Учётная запись</h2><p>{session.user.name}</p>
        <button className={styles.button} type="button" onClick={() => mutate("/session", "DELETE")} disabled={pending}>Выйти из аккаунта</button>
      </section>}
      {section === "notifications" && (inbox?.length ? <ul className={styles.notifications}>{inbox.map((item) => <li key={item.id}>
        <div><strong>{notices[item.type]} · №{item.task_number}</strong><br/>{item.reason && <><span>{item.reason}</span><br/></>}<time dateTime={item.created_at}>{stamp(item.created_at)}</time></div>
        {!item.read_at && <button type="button" className={styles.button} disabled={!session || pending}
          onClick={() => mutate(`/notifications/${item.id}/read`, "PUT")}>Отметить прочитанным</button>}
      </li>)}</ul> : !taskError && <p className={styles.empty}>{inbox ? "Уведомлений пока нет." : "Загружаем уведомления…"}</p>)}
    </main>
    {selected && session && <AdminTaskDetails selected={selected} session={session} close={() => setSelected(null)} saved={() => setReload(v => v + 1)} />}
  </div>;
}
