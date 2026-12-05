# Текущий контроль № 1: backend-сервис заказов

## Сервис заказов

Рабочий прототип backend-сервиса заказов: предметная модель и бизнес-логика, HTTP REST API, документация, модульные тесты.

## Быстрый старт

Запуск командой: 

```bash
make run
```

Дефолтный адресс: `http://localhost:8080` (меняется парметром `HTTP_ADDR`)

Проверка `health`:

```bash
curl -i http://localhost:8080/health
```

Ожидаемый вывод:

```text
HTTP/1.1 200 OK
Content-Type: application/json
Date: Sat, 05 Dec 2026 06:36:00 GMT
Content-Length: 16

{"status":"ok"}
```

## API, Swagger

Ссылка на Swagger после запуска приложения: [http://localhost:8080/swagger/index.html](http://localhost:8080/swagger/index.html)

| Метод | Путь | Назначение | Успешный ответ |
|---|---|---|---|
| `GET` | `/health` | Проверить доступность сервиса | `200 OK` |
| `POST` | `/api/v1/orders` | Создать заказ | `201 Created` |
| `GET` | `/api/v1/orders` | Получить список заказов | `200 OK` |
| `GET` | `/api/v1/orders/{id}` | Получить заказ по ID | `200 OK` |
| `PATCH` | `/api/v1/orders/{id}/status` | Изменить статус заказа | `200 OK` |
| `GET` | `/api/v1/orders/{id}/history` | Получить историю статусов заказа | `200 OK` |

## Бизнес-логика

### Модель данных

Позиция заказа

```json
{
  "name": "Keyboard",
  "quantity": 1,
  "price": 500000
}
```

`price` хранится целым числом в минимальных денежных единицах, например в копейках.

### Заказ

Заказ содержит:

- уникальный идентификатор;
- непустой список позиций;
- рассчитанную итоговую стоимость;
- текущий статус;
- дату создания;
- историю статусов.

Итоговая стоимость рассчитывается как сумма `price × quantity` по всем позициям.

### Статусы и переходы

Допустимые статусы:

- `new`;
- `processing`;
- `completed`;
- `cancelled`.

Новый заказ автоматически получает статус `new`. Допустимы только переходы:

- `new → processing`;
- `new → cancelled`;
- `processing → completed`;
- `processing → cancelled`.

Статусы `completed` и `cancelled` являются конечными.

### Пример создания заказа:

```json
{
  "items": [
    {
      "name": "Keyboard",
      "quantity": 1,
      "price": 500000
    }
  ]
}
```

Пример изменения статуса:

```json
{
  "status": "processing"
}
```

### Ошибки и HTTP-коды

| Ситуация | Код |
|---|---:|
| Некорректный JSON или невалидные данные | 400 Bad Request |
| Заказ не найден | 404 Not Found |
| Недопустимый переход статуса | 409 Conflict |
| Неожиданная внутренняя ошибка | 500 Internal Server Error |

Единый формат ответа:

```json
{
  "error": "status transition is not allowed",
  "code": "INVALID_STATUS_TRANSITION"
}
```

## Архитектура

```text
HTTP request → handler → service → repository → in-memory storage
```

- `handler` читает HTTP-запрос, валидирует его формат, вызывает сервис и преобразует результат в HTTP-ответ;
- `service` содержит бизнес-правила и не зависит от конкретного хранилища;
- `repository` хранит и возвращает данные;
- зависимости передаются через конструкторы и интерфейсы.

Текущая структура:

```text
cmd/api/main.go
internal/order/
internal/service/
internal/repository/memory/
internal/handler/
docs/
```

## Тесты и проверки

Запустить тесты:

```bash
make test
```

Проверить покрытие (необходимо 80% покрытия в пакете internal/service):

```bash
make cover
```

Санитарная проверка кода:

```bash
make vet
```

Проверка сборки проекта:

```bash
make build
```

Все проверки вместе:

```bash
make check
```
