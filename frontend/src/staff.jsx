import {useEffect, useRef, useState} from "react";
import {createRoot} from "react-dom/client";
import {request} from "./staffApi";
import {Admin} from "./Admin";
import {PushSettings} from "./PushSettings";
import {Brand} from "./Brand";
import styles from "./staff.module.css";

const formatTime = new Intl.DateTimeFormat("ru", {hour: "2-digit", minute: "2-digit"});
const problemNames = {
  MISSING_SUPPLIES: "Нет бумаги", FULL_BIN: "Переполнена урна", WET_FLOOR: "Мокрый пол",
  OTHER: "Другое", UNSPECIFIED: "Нужна уборка", NORMAL_DIRT: "Обычное загрязнение",
  HEAVY_DIRT: "Сильное загрязнение",
};
const priorities = {CRITICAL: "Критический", HIGH: "Высокий", MEDIUM: "Средний", STANDARD: "Стандартный"};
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
      const next = new URLSearchParams(window.location.search).get("next");
      let workerURL = "/worker";
      if (next) {const target = new URL(next, window.location.origin); if (target.origin === window.location.origin && target.pathname === "/worker") workerURL = target.pathname + target.search;}
      window.location.replace(session.user.role === "ADMIN" ? "/admin" : workerURL);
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
        const [session, shift, current, available] = await Promise.all([
          request("/session", {signal}), request("/worker/shift", {signal}),
          request("/worker/assignments/current", {signal}),
          request("/worker/tasks/available", {signal}),
        ]);
        if (!signal.aborted) {
          setData({session, shift, current, available, receivedAt: Date.now()});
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

function TaskCard({task, children}) {
  return <div className={styles.assignment} id={`task-${task.task_id}`} tabIndex={-1}>
    <div className={styles.taskHeading}>
      <h3>Задача №{task.task_number}</h3>
    </div>
    <div className={styles.address}>
      <strong>{task.location.room}</strong>
      <span>{task.location.building_name} · этаж {task.location.floor}</span>
    </div>
    <dl className={styles.taskDetails}>
      <div><dt>Проблема</dt><dd>{(task.problem_types || [task.problem_type]).map(type => problemNames[type] || type).join(", ")}</dd></div>
      <div><dt>Приоритет</dt><dd>{priorities[task.priority]}</dd></div>
      {task.comment && <div><dt>Комментарий</dt><dd>{task.comment}</dd></div>}
    </dl>
    {children}
  </div>;
}

function AssignmentPanel({data, pending, perform}) {
  const {current, shift, available, receivedAt} = data;
  const assignment = current.assignment;
  const onShift = shift.shift?.status === "ACTIVE";
  const canClaim = onShift && shift.available && !assignment;
  const offer = assignment?.task_status === "ASSIGNED";
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!offer) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [offer]);

  const tasks = (available?.tasks || []).filter((task) => task.task_id !== assignment?.task_id);
  if (!assignment && tasks.length === 0) {
    return <section className={styles.assignment}>
      <h2>Текущая задача</h2>
      <p>{!onShift ? "Выйдите на смену, чтобы получать задачи."
        : !shift.available ? "Чтобы получать задачи, отметьте доступность на смене."
        : "Назначений пока нет"}</p>
    </section>;
  }

  return <>
    {assignment && <section className={styles.myTask}>
      <h2>Моя задача</h2>
      <TaskCard task={assignment}>
        <AssignmentActions assignment={assignment} onShift={onShift} serverTime={current.server_time}
          elapsed={Math.max(0, now - receivedAt)} pending={pending} perform={perform} />
      </TaskCard>
    </section>}
    {tasks.length > 0 && <section className={styles.queueSection}>
      <h2>Активные задачи корпуса</h2>
      {tasks.map((task) => <TaskCard key={task.task_id} task={task}>
        <p>{({CREATED: "В очереди", ASSIGNED: "Назначена сотруднику", ACCEPTED: "Принята сотрудником", IN_PROGRESS: "В работе"})[task.task_status]}</p>
        {canClaim && task.task_status === "CREATED" && <div className={styles.assignmentActions}>
          <button type="button" className={styles.primary} disabled={pending}
            onClick={() => perform(`/worker/tasks/${task.task_id}/claim`, "POST", {}, "Задача назначена вам.")}>
            Принять задачу
          </button>
        </div>}
      </TaskCard>)}
    </section>}
  </>;
}

function AssignmentActions({assignment, onShift, serverTime, elapsed, pending, perform}) {
  const [confirmation, setConfirmation] = useState(null);
  const offer = assignment.task_status === "ASSIGNED";
  const shiftEnded = !onShift || assignment.attention_reasons.includes("SHIFT_ENDED_WITH_TASK");
  const reported = assignment.attention_reasons.includes("WORKER_ISSUE");
  const remaining = Date.parse(assignment.respond_by) - Date.parse(serverTime) - elapsed;
  const expired = offer && remaining <= 0;
  if (shiftEnded && offer) return <p>Смена завершена. Предложение задачи больше недоступно.</p>;
  if (expired) return <p role="status">Время принятия задачи истекло.</p>;

  const path = `/worker/assignments/${assignment.assignment_id}/actions`;
  return <>
    {shiftEnded && <p role="status">Смена завершена. Вы можете выполнить задачу или вернуть её в очередь.</p>}
    {reported && <p role="status">О проблеме сообщено администратору. Вы можете завершить задачу или отказаться от неё.</p>}
    <div className={styles.assignmentActions}>
      {offer ? <button type="button" className={styles.primary} disabled={pending}
        onClick={() => perform(path, "POST", {action: "ACCEPT"})}>Принять задачу</button>
      : <>
        <button type="button" className={styles.primary} disabled={pending}
          onClick={() => setConfirmation("COMPLETE")}>Выполнено</button>
        <button type="button" className={styles.secondary} disabled={pending}
          onClick={() => setConfirmation("DECLINE")}>Отказаться</button>
      </>}
    </div>
    {confirmation && <TaskConfirmation key={`${assignment.assignment_id}-${confirmation}`} action={confirmation}
      number={assignment.task_number} cancel={() => setConfirmation(null)} confirm={() => {
        setConfirmation(null);
        perform(path, "POST", {action: confirmation}, confirmation === "COMPLETE" ? "Уборка завершена." : "Задача возвращена в очередь.");
      }}/ >}
  </>;
}

function TaskConfirmation({action, number, cancel, confirm}) {
  const dialog = useRef(null);
  const complete = action === "COMPLETE";
  useEffect(() => {
    const node = dialog.current;
    node.showModal();
    return () => node.close();
  }, []);
  return <dialog ref={dialog} className={styles.confirmDialog} aria-labelledby="task-confirm-title" aria-describedby="task-confirm-description"
    onCancel={event => {event.preventDefault(); cancel();}} onClose={cancel}>
    <h2 id="task-confirm-title">{complete ? "Завершить задачу?" : "Отказаться от задачи?"}</h2>
    <p id="task-confirm-description">{complete ? `Задача №${number} будет отмечена как выполненная.`
      : `Задача №${number} вернётся в очередь. Её сможете принять вы или другой сотрудник.`}</p>
    <div className={styles.confirmActions}>
      <button type="button" className={styles.secondary} autoFocus onClick={cancel}>Отмена</button>
      <button type="button" className={styles.primary} onClick={confirm}>{complete ? "Да, выполнено" : "Да, отказаться"}</button>
    </div>
  </dialog>;
}

function Cabinet() {
  const {data, error, refresh} = useLiveCabinet();
  const running = useRef(false);
  const [pending, setPending] = useState(false);
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState("");

  const targetTask = new URLSearchParams(window.location.search).get("task");
  const focusedTask = useRef(null);
  useEffect(() => {
    if (!data || !targetTask || focusedTask.current === targetTask) return;
    const node = document.getElementById(`task-${targetTask}`);
    if (node) {node.scrollIntoView({block: "center"}); node.focus({preventScroll: true}); focusedTask.current = targetTask;}
  }, [data, targetTask]);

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
      {targetTask && data && data.current.assignment?.task_id !== targetTask && !(data.available?.tasks || []).some(task => task.task_id === targetTask) && <Status>Эта задача уже закрыта или недоступна. Ниже показана актуальная очередь вашего корпуса.</Status>}
      {data ? <>
        <ShiftPanel data={data.shift} pending={pending} perform={perform} />
        <PushSettings session={data.session} />
        <AssignmentPanel data={data} pending={pending} perform={perform} />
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
