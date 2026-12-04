# cleaning-operating-system

- [Техническое задание CleanOps](CleanOps_TZ_updated.md)
- [Контракты HTTP, Kafka и хранения](contracts/README.md)
- [План реализации MVP](PLAN.md)
- [Архитектура Go-сервиса](ARCHITECTURE.md)

## Запуск каркаса

1. Скопируйте `.env.example` в `.env`. Укажите пароль PostgreSQL и отдельные пароли администратора и демосотрудников. Пароли учётных записей должны содержать от 12 до 128 символов.
2. Выполните `docker compose up --build --wait`. Compose поднимает PostgreSQL и Kafka, применяет миграции, создаёт топики и запускает HTTP-сервис.
3. Проверьте `curl -fsS -o /dev/null -w '%{http_code}\n' http://localhost:8080/readyz`. Ответ `204` означает, что сервис подключён к базе. `/healthz` проверяет сам HTTP-процесс.

При первом запуске сервис создаёт администратора из `CLEANOPS_ADMIN_LOGIN` и `CLEANOPS_ADMIN_PASSWORD`. При включённом `CLEANOPS_DEMO_DATA` он добавляет два корпуса, помещения с QR, сотрудников `demo-worker-a`, `demo-worker-a2`, `demo-worker-b` и смены на текущий день. Повторный запуск сохраняет существующие пароли и QR-коды. Логин и пароль администратора можно убрать из окружения после первого запуска. Указанные учётные записи предназначены для кабинетов, которые подключаются на следующих этапах.

Остановить контейнеры с сохранением данных можно командой `docker compose down`.

## Проверка QR-заявки

При включённых демоданных следующая команда выведет ссылку на форму одного из помещений для стандартного порта `8080`.

```sh
docker compose exec -T postgres psql -U cleanops -d cleanops -Atc "SELECT 'http://localhost:8080/q/' || token FROM qr_codes WHERE revoked_at IS NULL ORDER BY location_id LIMIT 1"
```

Откройте ссылку и нажмите «Отправить заявку». Поля «Тип проблемы» и «Комментарий» можно оставить пустыми. `CLEANOPS_REPORTS_PER_MINUTE` задаёт лимит запросов на отправку с одного IP-адреса на экземпляр сервиса. По умолчанию разрешено 60 запросов в минуту.

## Генерация и сборка

Локальные команды требуют Go 1.26 или новее.

```sh
make generate
go test ./...
go build ./...
```

OpenAPI-код записывается в `internal/generated`, sqlc генерирует запросы в `internal/repository/sqlc`. Команда `make generate` использует закреплённые версии генераторов.
