import styles from "./admin.module.css";

export const problems = {
  MISSING_SUPPLIES: "Нет бумаги", FULL_BIN: "Переполнена урна", WET_FLOOR: "Мокрый пол",
  OTHER: "Другое", UNSPECIFIED: "Не указан", NORMAL_DIRT: "Обычное загрязнение", HEAVY_DIRT: "Сильное загрязнение",
};

export function Search({label, value, onChange}) {
  return <label className={styles.search}>
    <span className={styles.searchIcon} aria-hidden="true" />
    <input type="search" aria-label={label} placeholder={label} maxLength={120} value={value}
      onChange={(event) => onChange(event.target.value)} />
  </label>;
}

export function Buildings({items, value, onChange}) {
  return <select aria-label="Корпус" value={value} onChange={(event) => onChange(event.target.value)}>
    <option value="">Все корпуса</option>
    {items.map(({id, name}) => <option value={id} key={id}>{name}</option>)}
  </select>;
}
