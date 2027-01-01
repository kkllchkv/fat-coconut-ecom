# Оплата руками

Здесь вы оплатите заказ тестовой картой в браузере, а потом сломаете оплату тремя способами. Нужны запущенные контейнеры: `docker compose up -d --build`. Если хотите просто купить кокос мышкой, откройте http://localhost:8080. Команды выполняйте по порядку в одном окне терминала.

```
orders ──order.created──▶ Kafka ──▶ payments ──открыть сессию──▶ gateway
   ▲                                   ▲                           │ ▲
   │                                   └──────── вебхук ───────────┘ │ карта
   └──payment.succeeded── Kafka ◀── payments                         вы
```

`gateway` играет роль чужой платёжной системы. Вебхук это запрос, которым она сама сообщает магазину итог.

## 1. Подготовка

```bash
curl -s localhost:8081/api/auth/register -d '{"email":"coco@example.com","password":"coconut123"}'
TOKEN=$(curl -s localhost:8081/api/auth/login -d '{"email":"coco@example.com","password":"coconut123"}' | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])')
field() { python3 -c 'import sys,json; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
order() { curl -s localhost:8082/api/orders -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(python3 -c 'import uuid; print(uuid.uuid4())')" -d '{"items":[{"product_id":1,"quantity":1}]}' | field id; }
payment() { curl -s "localhost:8083/api/payments?order_id=$1" -H "Authorization: Bearer $TOKEN" | python3 -m json.tool --no-ensure-ascii; }
status() { curl -s localhost:8082/api/orders/$1 -H "Authorization: Bearer $TOKEN" | field status; }
```

Последние четыре строки ничего не выводят: это короткие команды, чтобы дальше не повторять длинные. Ответ `email_taken` на первую строку тоже нормален, если пользователь уже есть. Токен живёт 15 минут: если команды начнут отвечать ошибкой, выполните строку с `TOKEN` ещё раз.

## 2. Оплата картой

```bash
ORDER=$(order); sleep 2
payment $ORDER
```

Статус `PENDING`, а в `checkout_url` лежит ссылка. Откройте её в браузере и введите `4242 4242 4242 4242`. После оплаты браузер вернётся в магазин на `localhost:8080`. Там он попросит войти: заказ создал `curl`, а не браузер. Проверим итог командой:

```bash
status $ORDER
docker compose logs gateway | grep 'вебхук доставлен' | tail -1
docker compose logs orders | grep 'событие обработано' | tail -1
```

Заказ `PAID`. Браузер об этом магазину не сообщал, это сделал вебхук.

Для отказа создайте новый заказ теми же командами и введите `4000 0000 0000 0002`. Платёж станет `DECLINED`, а заказ останется `PENDING_PAYMENT`: до конца срока оплаты (15 минут от создания заказа) можно один раз попробовать снова. Если не попробовать или получить второй отказ по любой причине, заказ станет `PAYMENT_FAILED`, а бутылка вернётся на склад.

## 3. Вебхук потерялся

Сбои включаются для одного пользователя, поэтому параллельные тесты друг другу не мешают.

```bash
USER_ID=$(curl -s localhost:8081/api/auth/me -H "Authorization: Bearer $TOKEN" | field id)
scenario() { curl -s -X PUT localhost:8090/control/scenarios/$USER_ID -H 'X-Control-Token: control_token_local' -d "$1"; }
scenario '{"webhook":"missing"}'
ORDER=$(order); sleep 2
URL=$(curl -s "localhost:8083/api/payments?order_id=$ORDER" -H "Authorization: Bearer $TOKEN" | field checkout_url)
curl -s -o /dev/null -w '%{http_code}\n' $URL --data-urlencode 'card_number=4242 4242 4242 4242'
status $ORDER
```

Карту на этот раз ввёл `curl`. Деньги списаны (`303`), а заказ всё ещё `PENDING_PAYMENT`: магазин не знает об оплате. Подождите до 30 секунд и повторите `status $ORDER`. Он станет `PAID`, потому что `payments` сам спросил шлюз. Это называется сверкой.

## 4. Шлюз ответил слишком поздно

```bash
scenario '{"create_session":"timeout"}'
ORDER=$(order); sleep 8
payment $ORDER
docker compose logs payments | grep -E 'шлюз не ответил|сессия оплаты открыта' | tail -2
```

Первый запрос оборвался по таймауту, повтор прошёл. Сессия при этом одна: оба запроса несли один `Idempotency-Key`, и шлюз вернул уже созданную.

## 5. Поддельный вебхук

```bash
scenario '{}'
curl -s localhost:8083/webhooks/gateway -H 'X-Signature: t=1,v1=00' -d '{"type":"session.succeeded"}'
```

Ответ `invalid_signature`. Без секрета нельзя объявить свой заказ оплаченным: `payments` проверяет подпись HMAC.
