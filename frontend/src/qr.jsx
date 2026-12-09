import {useEffect, useRef, useState} from "react";
import {createRoot} from "react-dom/client";
import {CommentField} from "./CommentField";
import {browserStorage, loadDraft, saveDraft, clearDraft, retryDelay, sendReport} from "./reportDraft.mjs";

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
  const [restored] = useState(() => loadDraft(browserStorage(), form));
  const [status, setStatus] = useState(restored?.pending ? "retry" : "ready");
  const [feedback, setFeedback] = useState(restored ? "Данные восстановлены. " + (restored.pending ? "Результат прошлой отправки неизвестен. Нажмите «Повторить отправку» — дубль не появится." : "Можно отправить заявку.") : "");
  const [retryAfter, setRetryAfter] = useState(0);
  const [fieldsLocked, setFieldsLocked] = useState(Boolean(restored?.pending));
  const pendingRequest = useRef(restored?.pending || null);
  const requestKey = useRef(restored?.key || form.key);
  const formElement = useRef(null);
  const [storageUnavailable, setStorageUnavailable] = useState(false);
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

  function persist() {
    if (!formElement.current) return;
    const elements = formElement.current.elements;
    const saved = saveDraft(browserStorage(), form.action, {
      problem: elements.problem_type.value,
      comment: elements.comment.value,
      key: requestKey.current,
      pending: pendingRequest.current,
    });
    setStorageUnavailable(!saved);
  }
  useEffect(() => {
    const save = () => persist();
    const element = formElement.current;
    element?.addEventListener("input", save);
    element?.addEventListener("change", save);
    window.addEventListener("pagehide", save);
    return () => {
      element?.removeEventListener("input", save);
      element?.removeEventListener("change", save);
      window.removeEventListener("pagehide", save);
    };
  }, []);

  async function submit(event) {
    event.preventDefault();
    if (sending.current || status === "waiting" || status === "blocked") return;

    if (!pendingRequest.current) {
      const entries = Array.from(new FormData(event.currentTarget));
      pendingRequest.current = JSON.stringify(Object.fromEntries(entries.filter(([, value]) => value !== "")));
    }

    persist();
    sending.current = true;
    setStatus("sending");
    setFieldsLocked(true);
    setFeedback("");

    try {
      const response = await sendReport(form.action, requestKey.current, pendingRequest.current);
      if (response.status === 200 || response.status === 201) {
        clearDraft(browserStorage(), form.action);
        setStatus("registered");
        return;
      }

      const problem = await response.json().catch(() => null);
      setFeedback(problem?.message || requestError);
      switch (response.status) {
        case 400:
        case 415:
          pendingRequest.current = null;
          persist();
          setFieldsLocked(false);
          setStatus("retry");
          break;
        case 404:
        case 409:
          setStatus("blocked");
          break;
        case 429: {
          const delay = retryDelay(response.headers.get("Retry-After"));
          setRetryAfter(delay);
          setStatus(delay > 0 ? "waiting" : "retry");
          break;
        }
        default:
          setStatus("retry");
      }
    } catch {
      setFeedback("Не удалось подтвердить отправку. Данные сохранены в форме. Нажмите «Повторить отправку» — дубль не появится.");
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
    <form ref={formElement} method="post" action={form.action} onSubmit={submit} aria-busy={status === "sending"}>
      <h1>Сообщить о необходимости уборки</h1>
      <p className="intro">Мы передадим заявку в службу клининга</p>
      <RoomAddress room={form.room} building={form.building} floor={form.floor} />
      <fieldset className="fields" disabled={fieldsLocked}>
        <label htmlFor="problem">Тип проблемы <span>Необязательно</span></label>
        <select id="problem" name="problem_type" defaultValue={restored?.problem || ""}>
          <option value="">Не выбрано</option>
          {form.problems.map(({value, label}) => <option key={value} value={value}>{label}</option>)}
        </select>
        <CommentField maxLength={form.maxComment} defaultValue={restored?.comment || ""} />
      </fieldset>
      <button type="submit" disabled={disabled}>{label}</button>
      <p className="feedback" role="status" aria-live="polite">{feedback}{status === "waiting" ? ` Повторная отправка станет доступна через ${retryAfter} сек.` : ""}</p>
      {storageUnavailable && <p className="feedback">Браузер не разрешает сохранить черновик. Не закрывайте эту вкладку до подтверждения отправки.</p>}
      {status === "blocked" && <p className="feedback">Откройте действующий QR-код помещения. Если ошибка повторится, сообщите администратору.</p>}
    </form>
  );
}

const root = document.getElementById("qr-root");
createRoot(root).render(<div className="content"><ReportForm form={JSON.parse(root.dataset.props)} /></div>);
