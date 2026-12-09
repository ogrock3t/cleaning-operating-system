import {useEffect, useRef, useState} from "react";
import {Buildings, problems, Search} from "./AdminFilters";
import styles from "./admin.module.css";

function initials(name) {
  return name.trim().split(/\s+/).slice(0, 2).map((part) => part[0]).join("").toUpperCase();
}

export function AdminDirectory({section, overview}) {
  const {buildings, staff, rooms} = overview;
  const [query, setQuery] = useState("");
  const [building, setBuilding] = useState("");
  const [shift, setShift] = useState("");
  const buildingNames = new Map(buildings.map(({id, name}) => [id, name]));
  const search = query.trim().toLocaleLowerCase("ru");
  const isStaff = section === "staff";
  const matchesBuilding = (item) => !building || item.building_id === building;
  const includesSearch = (text) => text.toLocaleLowerCase("ru").includes(search);
  const items = isStaff
    ? staff.filter((item) => matchesBuilding(item) && includesSearch(item.name) && (!shift || item.on_shift === (shift === "on")))
    : rooms.filter((item) => matchesBuilding(item) && includesSearch(`${buildingNames.get(item.building_id) || ""} ${item.floor} ${item.room}`));

  return <>
    <div className={styles.directoryFilters}>
      <Search label={isStaff ? "Поиск по ФИО" : "Поиск по помещению"} value={query} onChange={setQuery} />
      {isStaff && <select aria-label="Статус смены" value={shift} onChange={(event) => setShift(event.target.value)}>
        <option value="">Все статусы</option><option value="on">В смене</option><option value="off">Не в смене</option>
      </select>}
      <Buildings items={buildings} value={building} onChange={setBuilding} />
    </div>
    {items.length > 0 ? <div className={styles.tableFrame}>
      <table className={styles.table} aria-label={isStaff ? "Список сотрудников" : "Список помещений"}>
        <thead>{isStaff ? <tr>
          <th scope="col">ФИО</th><th scope="col">Корпус</th><th scope="col">Статус</th><th scope="col">Текущие задачи</th>
        </tr> : <tr>
          <th scope="col">Помещение</th><th scope="col">Корпус</th><th scope="col">Этаж</th><th scope="col">QR-форма</th>
        </tr>}</thead>
        <tbody>{items.map((item) => isStaff ? <tr key={item.id}>
          <td><span className={styles.staffName}><span aria-hidden="true" className={`${styles.avatar} ${item.on_shift ? styles.green : ""}`}>{initials(item.name)}</span>{item.name}</span></td>
          <td>{buildingNames.get(item.building_id) || "—"}</td>
          <td><span className={`${styles.pill} ${item.on_shift ? styles.green : styles.neutral}`}>{item.on_shift ? "В смене" : "Не в смене"}</span></td>
          <td>{item.tasks}</td>
        </tr> : <tr key={item.id}>
          <td>{item.room}</td><td>{buildingNames.get(item.building_id) || "—"}</td><td>{item.floor}</td>
          <td>{item.qr_token ? <a href={`/q/${encodeURIComponent(item.qr_token)}`}>Открыть форму</a> : "—"}</td>
        </tr>)}</tbody>
      </table>
    </div> : <p className={styles.empty} role="status">{isStaff ? "Сотрудники не найдены." : "Помещения не найдены."}</p>}
  </>;
}

const chartColors = ["#187644", "#389459", "#5caa76", "#81b99a", "#547c90", "#8da2b2", "#b2bec6"];
const shortDate = new Intl.DateTimeFormat("ru", {day: "numeric", month: "short", timeZone: "UTC"});

function paintTrend(ctx, width, height, days) {
  const left = 34, right = width - 12, top = 14, bottom = height - 31;
  const peak = Math.max(3, ...days.map(({count}) => count));
  const step = Math.ceil(peak / 3);
  const max = step * 3;
  const points = days.map(({count}, index) => [left + index * (right - left) / Math.max(1, days.length - 1), bottom - count * (bottom - top) / max]);
  ctx.font = "11px system-ui, sans-serif";
  ctx.textBaseline = "middle";
  for (let count = 0; count <= max; count += step) {
    const y = bottom - count * (bottom - top) / max;
    ctx.fillStyle = "#526073";
    ctx.textAlign = "right";
    ctx.fillText(String(count), left - 8, y);
    ctx.strokeStyle = "#e0e5e9";
    ctx.lineWidth = 1;
    ctx.beginPath();
    ctx.moveTo(left, y);
    ctx.lineTo(right, y);
    ctx.stroke();
  }
  ctx.beginPath();
  points.forEach(([x, y], index) => index ? ctx.lineTo(x, y) : ctx.moveTo(x, y));
  ctx.lineTo(right, bottom);
  ctx.lineTo(left, bottom);
  ctx.closePath();
  const fill = ctx.createLinearGradient(0, top, 0, bottom);
  fill.addColorStop(0, "#a2d2b2");
  fill.addColorStop(1, "#f5faf6");
  ctx.fillStyle = fill;
  ctx.fill();
  ctx.beginPath();
  points.forEach(([x, y], index) => index ? ctx.lineTo(x, y) : ctx.moveTo(x, y));
  ctx.strokeStyle = "#187644";
  ctx.lineWidth = 2;
  ctx.stroke();
  const labels = Math.min(days.length, Math.max(2, Math.floor((right - left) / 52)));
  const last = days.length - 1;
  for (let label = 0; label < labels; label++) {
    const index = Math.round(label * last / (labels - 1 || 1));
    const [x, y] = points[index];
    ctx.beginPath();
    ctx.arc(x, y, 3, 0, 2 * Math.PI);
    ctx.fillStyle = "#fff";
    ctx.fill();
    ctx.stroke();
    ctx.fillStyle = "#526073";
    const text = shortDate.format(new Date(days[index].date));
    const inset = ctx.measureText(text).width / 2 + 2;
    ctx.textAlign = "center";
    ctx.fillText(text, Math.max(inset, Math.min(x, width - inset)), bottom + 19);
  }
}

function paintRing(ctx, width, height, types) {
  const total = types.reduce((sum, {count}) => sum + count, 0);
  const radius = Math.min(width, height) * .39;
  const full = 2 * Math.PI;
  let start = -Math.PI / 2;
  ctx.lineWidth = radius * .4;
  types.forEach(({count}, index) => {
    const angle = count / total * full;
    const space = types.length > 1 ? Math.min(.035, angle * .18) : 0;
    ctx.strokeStyle = chartColors[index % chartColors.length];
    ctx.beginPath();
    ctx.arc(width / 2, height / 2, radius, start + space / 2, start + angle - space / 2);
    ctx.stroke();
    start += angle;
  });
  ctx.fillStyle = "#121923";
  ctx.font = "650 20px system-ui, sans-serif";
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  ctx.fillText(String(total), width / 2, height / 2);
}

function Chart({data, draw, className}) {
  const canvas = useRef(null);
  useEffect(() => {
    const element = canvas.current;
    function resize() {
      const {width, height} = element.getBoundingClientRect();
      if (!width || !height) return;
      const ratio = window.devicePixelRatio || 1;
      element.width = Math.round(width * ratio);
      element.height = Math.round(height * ratio);
      const ctx = element.getContext("2d");
      if (!ctx) return;
      ctx.scale(ratio, ratio);
      draw(ctx, width, height, data);
    }
    const observer = new ResizeObserver(resize);
    observer.observe(element);
    return () => observer.disconnect();
  }, [draw, data]);
  return <canvas ref={canvas} className={className} aria-hidden="true" />;
}

export function AdminStatistics({statistics}) {
  const {total, completed, active, reports, days, problems: types} = statistics;
  return <>
    <p className={styles.muted}>Заявки по дате создания за выбранный период. Отменённые и объединённые дубли исключены. Обращения считаются по дате отправки, включая обращения по отменённым заявкам.</p>
    <div className={styles.metrics}>
      <div className={styles.card}><span>Всего заявок</span><strong>{total}</strong></div>
      <div className={styles.card}><span>Выполнено из них</span><strong>{completed}</strong></div>
      <div className={styles.card}><span>Остаются активными</span><strong>{active}</strong></div>
      <div className={styles.card}><span>Обращений</span><strong>{reports}</strong></div>
    </div>
    <div className={styles.charts}>
      <section className={styles.card}>
        <h2>Динамика заявок</h2>
        <Chart data={days} draw={paintTrend} className={styles.trend} />
        <details className={styles.chartData}>
          <summary>Заявки по дням</summary>
          <ul>{days.map(({date, count}) => <li key={date}><time dateTime={date}>{shortDate.format(new Date(date))}</time><strong>{count}</strong></li>)}</ul>
        </details>
      </section>
      <section className={styles.card}>
        <h2>По типам проблем</h2>
        <p className={styles.muted}>Одна заявка может содержать несколько типов. Доля считается среди всех типов, каждый тип учитывается один раз на заявку.</p>
        {types.length > 0 ? <div className={styles.breakdown}>
          <Chart data={types} draw={paintRing} className={styles.ring} />
          <ul>{types.map(({type, count}, index) => <li key={type}>
            <span className={styles.swatch} data-color={index % chartColors.length} aria-hidden="true" />
            <span>{problems[type] || type}</span><strong aria-label={`${count} заявок`}>{Math.round(count / Math.max(1, types.reduce((sum, item) => sum + item.count, 0)) * 100)}%</strong>
          </li>)}</ul>
        </div> : <p className={styles.muted}>За выбранный период заявок нет.</p>}
      </section>
    </div>
  </>;
}
