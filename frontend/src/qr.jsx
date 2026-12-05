import {useEffect, useRef, useState} from "react";
import {createRoot} from "react-dom/client";
import {CommentField} from "./CommentField";

const requestError = "Не удалось отправить заявку. Попробуйте ещё раз.";

function RoomAddress({room, building, floor}) {
  return (
    <section className="room" aria-label="Адрес помещения">
      <span className="room-pin" aria-hidden="true" />
      <div className="room-address">
        <strong>{building}</strong>
        <span>Этаж {floor}</span>
        <strong>{room}</strong>
        <small>Определено по QR-коду</small>
      </div>
    </section>
  );
}

function ReportForm({form}) {
  const [status, setStatus] = useState("ready");
  const [feedback, setFeedback] = useState("");
  const [retryAfter, setRetryAfter] = useState(0);
  const [fieldsLocked, setFieldsLocked] = useState(false);
  const pendingRequest = useRef(null);
  const sending = useRef(false);
  const confirmation = useRef(null);

  useEffect(() => {
    if (status === "registered") {
      document.title = "Заявка зарегистрирована | CleanOps";
      confirmation.current.focus();
    }
  }, [status]);

  useEffect(() => {
    if (status !== "waiting") return;
    const timeout = window.setTimeout(() => setStatus("retry"), retryAfter * 1000);
    return () => window.clearTimeout(timeout);
  }, [status, retryAfter]);

  async function submit(event) {
    event.preventDefault();
    if (sending.current || status === "waiting" || status === "blocked") return;

    if (!pendingRequest.current) {
      const entries = Array.from(new FormData(event.currentTarget));
      pendingRequest.current = JSON.stringify(Object.fromEntries(entries.filter(([, value]) => value !== "")));
    }

    sending.current = true;
    setStatus("sending");
    setFieldsLocked(true);
    setFeedback("");

    try {
      const response = await fetch(form.action, {
        method: "POST",
        headers: {"Content-Type": "application/json", "Idempotency-Key": form.key},
        body: pendingRequest.current,
      });
      if (response.status === 200 || response.status === 201) {
        setStatus("registered");
        return;
      }

      const problem = await response.json().catch(() => null);
      setFeedback(problem?.message || requestError);
      switch (response.status) {
        case 400:
        case 415:
          pendingRequest.current = null;
          setFieldsLocked(false);
          setStatus("retry");
          break;
        case 404:
        case 409:
          setStatus("blocked");
          break;
        case 429: {
          const delay = Number(response.headers.get("Retry-After"));
          setRetryAfter(delay);
          setStatus(delay > 0 ? "waiting" : "retry");
          break;
        }
        default:
          setStatus("retry");
      }
    } catch {
      setFeedback("Связь прервалась. Попробуйте отправить заявку ещё раз.");
      setStatus("retry");
    } finally {
      sending.current = false;
    }
  }

  if (status === "registered") {
    return (
      <section className="success" aria-labelledby="confirmation-title">
        <span className="success-mark" aria-hidden="true" />
        <h1 id="confirmation-title" ref={confirmation} tabIndex={-1}>Заявка зарегистрирована</h1>
      </section>
    );
  }

  const disabled = status === "sending" || status === "waiting" || status === "blocked";
  const label = {
    sending: "Отправляем…",
    waiting: "Повторить отправку",
    retry: "Повторить отправку",
  }[status] || "Отправить заявку";

  return (
    <form method="post" action={form.action} onSubmit={submit}>
      <h1>Сообщить о необходимости уборки</h1>
      <p className="intro">Мы передадим заявку в службу клининга</p>
      <RoomAddress room={form.room} building={form.building} floor={form.floor} />
      <fieldset className="fields" disabled={fieldsLocked}>
        <label htmlFor="problem">Тип проблемы <span>Необязательно</span></label>
        <select id="problem" name="problem_type">
          <option value="">Не выбрано</option>
          {form.problems.map(({value, label}) => <option key={value} value={value}>{label}</option>)}
        </select>
        <CommentField maxLength={form.maxComment} />
      </fieldset>
      <button type="submit" disabled={disabled}>{label}</button>
      <p className="feedback" role="status" aria-live="polite">{feedback}</p>
    </form>
  );
}

const root = document.getElementById("qr-root");
createRoot(root).render(<div className="content"><ReportForm form={JSON.parse(root.dataset.props)} /></div>);
