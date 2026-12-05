import {useEffect, useRef, useState} from "react";
import {createRoot} from "react-dom/client";
import {request} from "./staffApi";
import {Admin} from "./Admin";
import {Brand} from "./Brand";
import styles from "./staff.module.css";

const formatTime = new Intl.DateTimeFormat("ru", {hour: "2-digit", minute: "2-digit"});
const problemNames = {
  MISSING_SUPPLIES: "Нет бумаги", FULL_BIN: "Переполнена урна", WET_FLOOR: "Мокрый пол",
  OTHER: "Другое", UNSPECIFIED: "Нужна уборка", NORMAL_DIRT: "Обычное загрязнение",
  HEAVY_DIRT: "Сильное загрязнение",
};
const priorities = {CRITICAL: "Критический", HIGH: "Высокий", MEDIUM: "Средний", STANDARD: "Стандартный"};
const assignmentStates = {
  ASSIGNED: {label: "Ожидает принятия", action: "ACCEPT", button: "Принять задачу"},
  ACCEPTED: {label: "Задача принята", action: "START", button: "Начать уборку"},
  IN_PROGRESS: {label: "Уборка идёт", action: "COMPLETE", button: "Завершить уборку"},
};

function message(error) {
  return error.status ? error.message : "Не удалось связаться с сервисом. Проверьте подключение.";
}

function Status({children, error = false}) {
  return <p className={error ? styles.error : styles.feedback} role={error ? "alert" : "status"}>{children}</p>;
}

function Login() {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  async function signIn(event) {
    event.preventDefault();
    if (pending) return;
    const data = Object.fromEntries(new FormData(event.currentTarget));
    setPending(true);
    setError("");
    try {
      const session = await request("/session", {method:"POST", data});
      window.location.replace(session.user.role === "ADMIN" ? "/admin" : "/worker");
    } catch (problem) {
      setError(message(problem));
    } finally {
      setPending(false);
    }
  }

  return (
    <main className={styles.login}>
      <h1>Вход в кабинет</h1>
      <form className={styles.loginForm} onSubmit={signIn}>
        <label htmlFor="login">Логин</label>
        <input id="login" name="login" autoComplete="username" autoCapitalize="none" spellCheck={false} required maxLength={64} />
        <label htmlFor="password">Пароль</label>
        <input id="password" name="password" type="password" autoComplete="current-password" required />
        <button className={styles.primary} disabled={pending}>{pending ? "Входим…" : "Войти"}</button>
        <Status error>{error}</Status>
      </form>
    </main>
  );
}

function useLiveCabinet() {
  const [data, setData] = useState(null);
  const [error, setError] = useState("");
  const refresh = useRef(null);
  const requestInFlight = useRef(null);

  useEffect(() => {
    async function read(force = false) {
      if (requestInFlight.current && !force) return;
      requestInFlight.current?.abort();
      const readController = new AbortController();
      requestInFlight.current = readController;
      const {signal} = readController;
      try {
        const [session, shift, current, inbox] = await Promise.all([
          request("/session", {signal}), request("/worker/shift", {signal}),
          request("/worker/assignments/current", {signal}), request("/notifications?limit=20", {signal}),
        ]);
        if (!signal.aborted) {
          setData({session, shift, current, inbox, receivedAt: Date.now()});
          setError("");
        }
      } catch (problem) {
        if (signal.aborted) return;
        if (problem.status === 401) window.location.replace("/login");
        else setError(message(problem));
      } finally {
        if (requestInFlight.current === readController) requestInFlight.current = null;
      }
    }
    refresh.current = () => read(true);
    read();
    const refreshVisible = () => {
      if (document.visibilityState === "visible") read();
    };
    const timer = window.setInterval(refreshVisible, 3500);
    document.addEventListener("visibilitychange", refreshVisible);
    return () => {
      requestInFlight.current?.abort();
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", refreshVisible);
    };
  }, []);
  return {data, error, refresh};
}

function ShiftPanel({data, pending, perform}) {
  const shift = data.shift;
  const active = shift?.status === "ACTIVE";
  const planned = shift?.status === "PLANNED";
  const canUsePlannedShift = planned && Date.parse(data.server_time) >= Date.parse(shift.starts_at);

  function act(action) {
    const shiftId = action === "END" || canUsePlannedShift ? shift.id : undefined;
    perform("/worker/shift/actions", "POST", {action, shift_id: shiftId});
  }

  return (
    <section className={styles.shift} aria-labelledby="shift-heading">
      <div>
        <h2 id="shift-heading">Моя смена</h2>
        <p>{active ? (data.available ? "На смене · доступны для задач" : "На смене · недоступны для новых задач")
          : planned ? `Смена с ${formatTime.format(new Date(shift.starts_at))} до ${formatTime.format(new Date(shift.ends_at))}`
          : data.can_start ? "Вы вне смены" : "Запланированных смен нет"}</p>
      </div>
      <div className={styles.actions}>
        <button type="button" className={styles.primary} disabled={pending || !data.can_start} onClick={() => act("START")}>
          Выйти на смену
        </button>
        <button type="button" className={styles.secondary} disabled={pending || !active} onClick={() => act("END")}>
          Выйти со смены
        </button>
        {active && <button type="button" className={styles.secondary} disabled={pending}
          onClick={() => perform("/worker/availability", "PUT", {shift_id: shift.id, available: !data.available})}>
          {data.available ? "Стать недоступным" : "Стать доступным"}
        </button>}
      </div>
    </section>
  );
}

function DemoQueue({items}) {
  if (!items?.length) return null;
  return (
    <section className={styles.inbox} aria-labelledby="demo-queue-heading">
      <h2 id="demo-queue-heading">Демозадачи в очереди</h2>
      <ul>{items.map((item) => <li key={item.number}>
        <strong>№{item.number} · {item.room}</strong>
        <span>{problemNames[item.problem_type] || item.problem_type}</span>
      </li>)}</ul>
    </section>
  );
}

function AssignmentPanel({data, pending, perform}) {
  const {current, shift, receivedAt} = data;
  const assignment = current.assignment;
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (assignment?.task_status !== "ASSIGNED") return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [assignment?.task_status]);

  if (!assignment) {
    return (
      <section className={styles.assignment}>
        <h2>Текущая задача</h2>
        <p>{shift.available ? "Назначений пока нет" : shift.shift?.status === "ACTIVE"
          ? "Чтобы получать задачи, отметьте доступность на смене." : "Выйдите на смену, чтобы получать задачи."}</p>
      </section>
    );
  }
  const state = assignmentStates[assignment.task_status];
  const serverNow = Date.parse(current.server_time) + Math.max(0, now - receivedAt);
  const seconds = Math.max(0, Math.ceil((Date.parse(assignment.respond_by) - serverNow) / 1000));
  const expired = state.action === "ACCEPT" && seconds === 0;
  const active = shift.shift?.status === "ACTIVE" && !assignment.attention_reasons.includes("SHIFT_ENDED_WITH_TASK");
  return (
    <section className={styles.assignment} aria-labelledby="assignment-heading">
      <div className={styles.taskHeading}>
        <h2 id="assignment-heading">Задача №{assignment.task_number}</h2>
        <span>{state.label}</span>
      </div>
      <div className={styles.address}>
        <strong>{assignment.location.room}</strong>
        <span>{assignment.location.building_name} · этаж {assignment.location.floor}</span>
      </div>
      <dl className={styles.taskDetails}>
        <div><dt>Проблема</dt><dd>{problemNames[assignment.problem_type]}</dd></div>
        <div><dt>Приоритет</dt><dd>{priorities[assignment.priority]}</dd></div>
        {assignment.comment && <div><dt>Комментарий</dt><dd>{assignment.comment}</dd></div>}
      </dl>
      {state.action === "ACCEPT" && <p className={styles.timer}>{expired ? "Время принятия истекло" : `Примите задачу за ${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2,"0")}`}</p>}
      {!active && <p>Смена завершена. Задача передана администратору.</p>}
      {active && <button className={styles.primary} disabled={pending || expired}
        onClick={() => perform(`/worker/assignments/${assignment.assignment_id}/actions`, "POST", {action:state.action},
          state.action === "COMPLETE" ? "Уборка завершена." : "")}>{state.button}</button>}
    </section>
  );
}

function NotificationList({inbox, pending, perform}) {
  const labels = {
    ASSIGNMENT_OFFERED:"Новое назначение", TASK_OVERDUE:"Просроченная задача",
    CANDIDATES_EXHAUSTED:"Нет доступных сотрудников", WORKER_ISSUE:"Проблема с выполнением",
    SHIFT_ENDED_WITH_TASK:"Смена закончена с активной задачей",
  };
  return (
    <section className={styles.inbox} aria-labelledby="notifications-heading">
      <h2 id="notifications-heading">Уведомления</h2>
      {!inbox.items.length ? <p>Уведомлений пока нет</p> : (
        <ul>{inbox.items.map((item) => <li key={item.id}>
          <div><strong>{labels[item.type]} · №{item.task_number}</strong>
            <time dateTime={item.created_at}>{formatTime.format(new Date(item.created_at))}</time></div>
          {!item.read_at && <button className={styles.secondary} disabled={pending}
            onClick={() => perform(`/notifications/${item.id}/read`, "PUT")}>Отметить прочитанным</button>}
        </li>)}</ul>
      )}
    </section>
  );
}

function Cabinet() {
  const {data, error, refresh} = useLiveCabinet();
  const running = useRef(false);
  const [pending, setPending] = useState(false);
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState("");

  async function perform(path, method, dataInput, success = "") {
    if (running.current) return;
    running.current = true;
    setPending(true);
    setNotice("");
    setProblem("");
    try {
      await request(path, {method, data:dataInput, csrf:data.session.csrf_token});
      if (path === "/session") {
        window.location.replace("/login");
        return;
      }
      setNotice(success);
    } catch (err) {
      if (err.status === 401) window.location.replace("/login");
      else setProblem(message(err));
    } finally {
      await refresh.current?.();
      running.current = false;
      setPending(false);
    }
  }

  return (
    <main className={styles.cabinet}>
      <div className={styles.intro}>
        <div><h1>Кабинет сотрудника</h1>{data && <p>{data.session.user.name}</p>}</div>
        {data && <button className={styles.secondary} onClick={() => perform("/session", "DELETE")} disabled={pending}>Выйти</button>}
      </div>
      <Status error>{problem || error}</Status>
      <Status>{notice}</Status>
      {data ? <>
        <ShiftPanel data={data.shift} pending={pending} perform={perform} />
        <AssignmentPanel data={data} pending={pending} perform={perform} />
        <DemoQueue items={data.shift.demo_queue} />
        <NotificationList inbox={data.inbox} pending={pending} perform={perform} />
      </> : !error && <Status>Загружаем смену и задачи…</Status>}
    </main>
  );
}

function App() {
  if (window.location.pathname === "/admin") return <Admin />;
  return (
    <>
      <header className={styles.header}><div><Brand /></div></header>
      {window.location.pathname === "/login" ? <Login /> : <Cabinet />}
    </>
  );
}

createRoot(document.getElementById("staff-root")).render(<App />);
