# Сервис заказов на Go и PostgreSQL

REST API создаёт заказы, рассчитывает их стоимость и ведёт историю статусов. Заказы, позиции и история хранятся в PostgreSQL и сохраняются после перезапуска приложения.

## Быстрый старт:

```sh
git clone https://github.com/dubrunkXstal/GOX5HW.git
cd GOX5HW/final-project
```

### Docker Compose

Из каталога `final-project/` можно запустить весь сервис одной командой. Нужен только Docker с Compose v2 или новее; Go и `migrate` на хосте устанавливать не нужно.

```sh
cp -n .env.example .env
docker compose up --build -d
docker compose ps -a
```

Если `.env` уже существовал, добавьте в него `COMPOSE_DB_PASSWORD` из `.env.example` (не перезаписывайте свои настройки). Для локальной разработки используйте пароль из URL-безопасных символов. Compose ждёт готовности PostgreSQL, запускает `migrate up`, затем API. Состояние `Exited (0)` у `migrate` означает успех. Когда API станет `healthy`, проверьте `curl -fsS http://localhost:8080/health` или откройте [Swagger UI](http://localhost:8080/swagger/index.html). Если порт занят, задайте `API_PORT=8081` в `.env` и подставьте его в адрес.

База доступна контейнерам по `db:5432`, но её порт не публикуется на хосте. Это отдельная база в именованном томе Compose, а не база запущенного вручную сервера. Для диагностики: `docker compose logs db migrate api`. Для проверки сохранения заказа перезапустите только API (`docker compose restart api`). Команда `docker compose down` останавливает стек и сохраняет том; **`docker compose down -v` удаляет данные**.

### Альтернатива: запуск Go-сервиса на хосте

#### Зависимости:

- Git
- Go 1.23.0 или новее
- Docker с запущенным движком
- `make`
- `curl`
- [CLI golang-migrate](https://github.com/golang-migrate/migrate/tree/master/cmd/migrate) с поддержкой PostgreSQL (на macOS: `brew install golang-migrate`).

Команды рассчитаны на Bash/Zsh. Для примеров ниже нужны свободные порты `5433` и `8080`.

**1. Клонируйте репозиторий и загрузите настройки.** Все команды проекта выполняются из `final-project/`, где лежит `go.mod`.

```sh
cp .env.example .env
set -a
. ./.env
set +a
```

Приложение не читает `.env` автоматически. В новом терминале повторите последние три строки из каталога `final-project/`. Не добавляйте `.env` с реальными паролями в Git.

| Переменная | Назначение |
|---|---|
| `DATABASE_URL` | Обязательная строка подключения приложения и миграций (в примере — `orders_dev`). |
| `TEST_DATABASE_URL` | Отдельная база интеграционных тестов (`orders_test`). Без переменной эти тесты пропускаются. |
| `HTTP_ADDR` | Адрес HTTP-сервера. В примере `127.0.0.1:8080`; без переменной приложение слушает `:8080`. |

**2. Поднимите PostgreSQL 16.** При первом запуске образ создаст пользователя `orders` и базу `orders_dev`. Пароль ниже — только для локального примера.

```sh
docker run -d --name orders-pg-dev \
  -e POSTGRES_USER=orders -e POSTGRES_PASSWORD=local_only -e POSTGRES_DB=orders_dev \
  -p 127.0.0.1:5433:5432 -v orders-pg-data:/var/lib/postgresql/data postgres:16
```

Дождитесь готовности сервера, затем **один раз** создайте тестовую базу:

```sh
until docker exec orders-pg-dev pg_isready -h 127.0.0.1 -U orders -d orders_dev; do sleep 1; done
docker exec orders-pg-dev createdb -U orders orders_test
```

Для уже настроенного, но остановленного контейнера достаточно `docker start orders-pg-dev`; создавать контейнер и базы заново не нужно.

**3. Примените миграции и запустите API.** Приложение проверяет подключение к базе при старте, но не создаёт таблицы само.

```sh
migrate -path ./migrations -database "$DATABASE_URL" up
make run
```

В другом терминале: `curl -fsS http://localhost:8080/health` → `{"status":"ok"}`. [Swagger UI](http://localhost:8080/swagger/index.html) доступен без установки генератора. Повторный запуск `migrate ... up` без новых миграций вернёт `no change`. Для проверки версии замените `up` на `version`. Откат `down 1` для первой миграции **удаляет таблицы и данные**: проверяйте его только на одноразовой базе.

## Проверка сохранения заказа

Во втором терминале создайте заказ. Ожидается `201 Created`, `status: new`, `total_price: 250` и сгенерированный `id`:

```sh
base=http://localhost:8080/api/v1/orders
curl -i "$base" -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Tea","quantity":2,"price":100},{"name":"Milk","quantity":1,"price":50}]}'
```

Введите **ID из ответа**:

```sh
printf 'ID заказа: '; read -r id
curl -i -X PATCH "$base/$id/status" -H 'Content-Type: application/json' -d '{"status":"processing"}'
```

В первом терминале остановите **только Go-сервис** (`Ctrl-C`) и снова выполните `make run`. Во втором проверьте:

```sh
curl -fsS "$base/$id"
curl -fsS "$base/$id/history"
```

Заказ должен сохранить обе позиции в исходном порядке и статус `processing`. В истории должны остаться две записи: `new`, затем `processing`.

## API и бизнес-правила

| Метод | Путь | Результат |
|---|---|---|
| `GET` | `/health` | `200` — сервис отвечает |
| `POST` | `/api/v1/orders` | `201` — созданный заказ |
| `GET` | `/api/v1/orders` | `200` — список заказов (`[]`, если заказов нет) |
| `GET` | `/api/v1/orders/{id}` | `200` — один заказ |
| `PATCH` | `/api/v1/orders/{id}/status` | `200` — обновлённый заказ |
| `GET` | `/api/v1/orders/{id}/history` | `200` — история статусов по порядку |

Заказ содержит хотя бы одну позицию. Имя товара непустое, количество и цена положительные. Цены хранятся целыми числами в минимальных денежных единицах; итог — сумма `price × quantity`. Новый заказ получает статус `new`. Из `new` можно перейти в `processing` или `cancelled`; из `processing` — в `completed` или `cancelled`. Оба конечных статуса неизменяемы.

Неверный JSON, ID или неизвестный статус дают `400`; отсутствующий заказ — `404`; недопустимый переход — `409`; внутренняя ошибка — `500`. Например:

```json
{"error":"status transition is not allowed","code":"INVALID_STATUS_TRANSITION"}
```

## Архитектура

`HTTP → handler → service → repository → PostgreSQL`

- `cmd/api` собирает зависимости, открывает пул `pgx` и обрабатывает `SIGINT`/`SIGTERM`: до 10 секунд на завершение HTTP-запросов, затем закрытие пула.
- `internal/handler` отвечает за JSON, HTTP-коды и middleware. Заголовок ответа `X-Request-ID` позволяет найти запрос в структурированном логе.
- `internal/service` проверяет бизнес-правила; `internal/order` описывает модель, ошибки и интерфейс репозитория.
- `internal/repository/postgres` сохраняет заказ, позиции и историю в транзакции. При смене статуса строка заказа блокируется, а статус и запись истории меняются вместе. `internal/repository/memory` используется в тестах, а не для хранения данных запущенного сервиса.
- `migrations/` содержит схему и откат
- `docs/` — сгенерированный Swagger. После изменения аннотаций запустите `swag init -g cmd/api/main.go -o docs`

## Тесты и CI

```sh
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

Тесты сервиса используют подмену репозитория, HTTP-тесты — `httptest`, интеграционные тесты — настоящий PostgreSQL. Чтобы убедиться, что последние **выполнились**, загрузите `.env` и запустите:

```sh
: "${TEST_DATABASE_URL:?Загрузите .env с адресом отдельной тестовой базы}"
go test -v -count=1 ./internal/repository/postgres
```

Проверьте `PASS`, а не `SKIP`, рядом с именами тестов. База `orders_test` должна существовать; пользователю нужно право создавать схемы. Тесты сами создают отдельные схемы, применяют миграции и удаляют схемы после проверки. Они проверяют в том числе откат частичной записи и конкурирующие переходы статусов.

`make cover` показывает покрытие `internal/service`. [GitHub Actions](../.github/workflows/final-project.yml) поднимает PostgreSQL 16 и запускает тесты с покрытием, проверку гонок, `vet` и сборку.
