# Возвраты, промокоды, письма и Redis руками

Здесь то, что появилось в магазине после первых оплат. Нужны запущенные контейнеры: `docker compose up -d --build`. Разделы независимы, но сначала выполните первый. Команды рассчитаны на одно окно терминала.

| Адрес | Что там |
|---|---|
| http://localhost:8080 | магазин |
| http://localhost:8080/admin | админка, видна только администратору |
| http://localhost:8025 | Mailpit, сюда приходят все письма |

## 1. Подготовка

```bash
curl -s localhost:8081/api/auth/register -d '{"email":"boss@example.com","password":"coconut123"}'
docker compose exec auth auth make-admin boss@example.com
token_for() { curl -s localhost:8081/api/auth/login -d "{\"email\":\"$1\",\"password\":\"coconut123\"}" | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])'; }
json() { python3 -m json.tool --no-ensure-ascii; }
field() { python3 -c 'import sys,json; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
uuid() { python3 -c 'import uuid; print(uuid.uuid4())'; }
TOKEN=$(token_for boss@example.com)
USER_ID=$(curl -s localhost:8081/api/auth/me -H "Authorization: Bearer $TOKEN" | field id)
order() { curl -s localhost:8082/api/orders -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(uuid)" -d '{"items":[{"product_id":1,"quantity":1}]}' | field id; }
payment() { curl -s "localhost:8083/api/payments?order_id=$1" -H "Authorization: Bearer $TOKEN"; }
pay() { curl -s -o /dev/null -w '%{http_code}\n' "$(payment $1 | field checkout_url)" --data-urlencode "card_number=${2:-4242 4242 4242 4242}"; }
scenario() { curl -s -X PUT localhost:8090/control/scenarios/$USER_ID -H 'X-Control-Token: control_token_local' -d "$1"; }
```

Роль записана в токене, поэтому её даёт команда на сервере, а не запрос к API, и видна она после нового входа. Токен живёт 15 минут: начнутся ответы `unauthorized`, выполните строку с `TOKEN` ещё раз.

## 2. Возврат денег

```bash
ORDER=$(order); sleep 2; pay $ORDER; sleep 2
PAYMENT=$(payment $ORDER | field id)
refund() { curl -s localhost:8083/api/admin/payments/$PAYMENT/refunds -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $2" -d "{\"amount\":$1}" | json; }
KEY=$(uuid)
refund 5000 $KEY
refund 5000 $KEY
refund 999999 $(uuid)
```

Первые два ответа это один и тот же возврат на 50 ₽: у них общий `Idempotency-Key`. Третий получит `refund_exceeds_paid`, потому что вернуть больше оплаченного нельзя. Посмотрите, что стало с заказом, и на журнал проводок:

```bash
sleep 2
curl -s localhost:8082/api/orders/$ORDER -H "Authorization: Bearer $TOKEN" | field status
curl -s "localhost:8083/api/admin/payments?order_id=$ORDER" -H "Authorization: Bearer $TOKEN" | python3 -c 'import sys,json; [print(l["kind"], l["account"], l["amount"]) for l in json.load(sys.stdin)["ledger"]]'
```

Заказ `PARTIALLY_REFUNDED`. У каждой операции в журнале две строки, которые в сумме дают ноль. Это двойная запись: если где-то сумма не ноль, деньги потерялись, и такая проверка хорошо ложится в тест.

Шлюз хранит оплаты только в памяти. Если его перезапустить, возврат по старому заказу не пройдёт и попадёт в админку, в «Stuck payments».

## 3. Банк списал не ту сумму

```bash
scenario '{"payment":"wrong_amount"}'
ORDER=$(order); sleep 2; pay $ORDER; sleep 2
payment $ORDER | json
scenario '{}'
```

`needs_review` стал `true`, а заказ всё ещё ждёт. Магазин сам не решает, что делать с чужими деньгами. Откройте http://localhost:8080/admin/stuck, войдите как `boss@example.com` и примите оплату или верните деньги.

Другие значения `payment`: `stuck` (банк долго думает) и `late_success` (деньги пришли после отмены заказа, магазин вернёт их сам).

## 4. Гонка за последний промокод

```bash
CODE=RACE$RANDOM
curl -s localhost:8082/api/admin/promo-codes -H "Authorization: Bearer $TOKEN" -d "{\"code\":\"$CODE\",\"percent\":50,\"max_uses\":1,\"once_per_customer\":false}" | json
for i in 1 2 3 4 5 6 7 8 9 10; do
  curl -s -o /dev/null -w '%{http_code}\n' localhost:8082/api/orders -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(uuid)" -d "{\"items\":[{\"product_id\":1,\"quantity\":1}],\"promo_code\":\"$CODE\"}" &
done; wait
```

Ровно один `201` и девять `409`. Заказ блокирует строку промокода в базе, поэтому остальные ждут и видят, что код уже кончился.

## 5. Сброс пароля письмом

```bash
curl -s localhost:8081/api/auth/register -d '{"email":"forgetful@example.com","password":"coconut123","language":"vi"}'
curl -si localhost:8081/api/auth/password-reset -d '{"email":"forgetful@example.com"}'
curl -si localhost:8081/api/auth/password-reset -d '{"email":"nobody@example.com"}'
```

Оба ответа одинаковые, иначе по ним узнавали бы, кто зарегистрирован. Письмо есть только одно: откройте http://localhost:8025. Оно на вьетнамском, потому что такой язык у аккаунта. Ссылка сработает один раз.

Mailpit умеет отвечать и тестам:

```bash
sleep 2
curl -s 'localhost:8025/api/v1/search?query=to:forgetful@example.com' | python3 -c 'import sys,json; [print(m["Created"], m["Subject"]) for m in json.load(sys.stdin)["messages"]]'
```

Теперь выключим почту:

```bash
docker compose stop mailpit
curl -s localhost:8081/api/auth/password-reset -d '{"email":"forgetful@example.com"}'
sleep 5
curl -s 'localhost:8084/api/admin/letters?status=PENDING' -H "Authorization: Bearer $TOKEN" | json
docker compose up -d --wait mailpit
```

Письмо ждёт в базе, `attempts` растёт. Через несколько секунд после возвращения почты оно придёт.

## 6. Redis

```bash
for i in 1 2; do curl -s -o /dev/null -D - 'localhost:8082/api/products?limit=3' | grep -i x-cache; done
docker compose exec redis redis-cli --scan
```

`MISS`, потом `HIT`: второй ответ взят из Redis, а не из базы. После любого заказа будет снова `MISS`, потому что остаток изменился.

Лимит на вход тоже живёт в Redis:

```bash
for i in 1 2 3 4 5 6; do curl -s -o /dev/null -w '%{http_code}\n' localhost:8081/api/auth/login -d '{"email":"forgetful@example.com","password":"wrong-password"}'; done
```

Пять раз `401`, потом `429`. Через минуту можно пробовать снова.

```bash
docker compose stop redis
curl -s -o /dev/null -D - 'localhost:8082/api/products?limit=3' | grep -iE 'HTTP|x-cache'
docker compose up -d --wait redis
```

`200` и `BYPASS`: без Redis магазин работает, просто медленнее и без лимита на вход.

## 7. Живой статус заказа

```bash
ORDER=$(order); sleep 2
curl -sN --max-time 8 localhost:8082/api/orders/$ORDER/events -H "Authorization: Bearer $TOKEN" &
sleep 2; pay $ORDER; wait
```

Соединение остаётся открытым, и события `order` и `payment` приходят в него сами, без повторных запросов. Это Server-Sent Events. Так же обновляется страница заказа в браузере.

## 8. Отзыв с поддельной фотографией

```bash
echo 'это не картинка' > /tmp/fake.jpg
curl -s localhost:8082/api/products/1/reviews -H "Authorization: Bearer $TOKEN" -F rating=5 -F text=Вкусно -F 'photo=@/tmp/fake.jpg;type=image/jpeg' | json
curl -s localhost:8082/api/products/8/reviews -H "Authorization: Bearer $TOKEN" -F rating=5 | json
```

Сначала `photo_not_supported`: сервис смотрит на содержимое файла, а не на имя. Потом `purchase_required`: этот товар вы не покупали.

## 9. Два языка

```bash
curl -s localhost:8082/api/products/3 -H 'Accept-Language: vi' | json
curl -s -G localhost:8082/api/products -H 'Accept-Language: vi' --data-urlencode 'q=xoai' | field total
```

Язык выбирает заголовок `Accept-Language`. Поиск не смотрит на диакритику, поэтому `xoai` находит `Xoài`.
