import {useEffect, useId, useRef, useState} from "react";
import styles from "./admin.module.css";

export function AdminPagination({page, pages, total, start, end, label, disabled = false, onChange}) {
  const [input, setInput] = useState(String(page));
  const id = useId();
  const change = useRef(onChange);
  useEffect(() => {change.current = onChange;}, [onChange]);
  useEffect(() => {setInput(String(page));}, [page]);
  useEffect(() => {
    const next = Number(input);
    if (disabled || !total || !Number.isSafeInteger(next) || next < 1 || next > pages || next === page) return;
    const timer = setTimeout(() => {
      setInput(String(next));
      change.current(next);
    }, 700);
    return () => clearTimeout(timer);
  }, [input, page, pages, total, disabled]);

  return <nav className={styles.pagination} aria-label={`Страницы ${label}`}>
    <span>{total ? `Показано ${start}–${end} из ${total}` : "Показано 0 из 0"}</span>
    <div>
      <button type="button" className={styles.iconButton} aria-label={`Предыдущая страница ${label}`}
        disabled={disabled || page <= 1} onClick={() => change.current(page - 1)}>‹</button>
      <div className={styles.pageJump} role="group" aria-label={`Переход к странице ${label}`}>
        <label htmlFor={id}>Страница</label>
        <input id={id} className={styles.pageInput} type="number" inputMode="numeric" min={1} max={pages} step={1}
          value={input} disabled={disabled || !total} onChange={event => setInput(event.target.value)} aria-label={`Номер страницы ${label}`}/>
        <span>из</span><span className={`${styles.pageInput} ${styles.pageTotal}`}>{pages}</span>
      </div>
      <button type="button" className={styles.iconButton} aria-label={`Следующая страница ${label}`}
        disabled={disabled || page >= pages} onClick={() => change.current(page + 1)}>›</button>
    </div>
  </nav>;
}
