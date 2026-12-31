# Контракты

Код и тесты пишутся по этим файлам. Если поведение меняется, сначала меняется контракт.

- `openapi/auth.yaml`, `orders.yaml`, `payments.yaml`: API магазина.
- `openapi/gateway.yaml`: API тестового платёжного шлюза.
- `events/*.schema.json`: схемы событий Kafka, примеры лежат в `events/examples/`.

## Топики

| Топик | Партиций | События | Пишет | Читает (consumer group) |
|---|---|---|---|---|
| `orders.events` | 3 | `order.created` | orders | payments (`payments-service`) |
| `payments.events` | 3 | `payment.succeeded`, `payment.failed` | payments | orders (`orders-service`) |
| `orders.events.dlq` | 1 | сообщения, которые payments не смог разобрать | payments | никто, смотрим вручную и в тестах |
| `payments.events.dlq` | 1 | сообщения, которые orders не смог разобрать | orders | никто, смотрим вручную и в тестах |

Ключ сообщения в основных топиках: `order_id` строкой. Значение: JSON в UTF-8.

## Общие правила

- Деньги передаются целым числом копеек.
- Время в UTC, формат RFC 3339.
- Доставка минимум один раз. Получатель отсекает дубли по `event_id`.
- Несовместимое изменение события получает новый `version` и новый файл схемы.
