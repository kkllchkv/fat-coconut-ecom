# Доставка, gRPC, WebSocket и трассировка руками

Оплаченный заказ теперь доставляет курьер. Вокруг этого три новые для тестов вещи: gRPC (API курьера), WebSocket (живая карта) и трассировка (путь запроса через все сервисы).

| Адрес | Что там |
|---|---|
| http://localhost:8080 | магазин, карта и слоты на странице оплаченного заказа |
| http://localhost:8080/admin/deliveries | доставки для администратора |
| `localhost:50051` | gRPC для курьеров |
| http://localhost:8086 | сценарии тестового курьера |
| http://localhost:16686 | Jaeger, пути запросов (включается отдельно) |
| http://localhost:9428/select/vmui | поиск по логам (включается отдельно) |

Команды рассчитаны на одно окно терминала. Запуск: `docker compose up -d --build`.

## 1. Посмотреть глазами

Купите что-нибудь картой `4242 4242 4242 4242` и вернитесь в заказ. Под статусом появится карта острова. Щёлкните по ней, напишите адрес, выберите время. Через несколько секунд тестовый курьер возьмёт заказ и поедет: он движется по карте без перезагрузки страницы. Поездка занимает минуту. В Mailpit (http://localhost:8025) придут письма о выезде и о доставке.

Чтобы тесты не ждали минуту, добавьте в `.env` строку `COURIER_TRIP=3s` и выполните `docker compose up -d`.

## 2. Подготовка

```bash
curl -s localhost:8081/api/auth/register -d '{"email":"buyer@example.com","password":"coconut123"}'
curl -s localhost:8081/api/auth/register -d '{"email":"rider@example.com","password":"coconut123"}'
docker compose exec auth auth make-courier rider@example.com
token_for() { curl -s localhost:8081/api/auth/login -d "{\"email\":\"$1\",\"password\":\"coconut123\"}" | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])'; }
json() { python3 -m json.tool --no-ensure-ascii; }
field() { python3 -c 'import sys,json; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
uuid() { python3 -c 'import uuid; print(uuid.uuid4())'; }
TOKEN=$(token_for buyer@example.com)
RIDER=$(token_for rider@example.com)
USER_ID=$(curl -s localhost:8081/api/auth/me -H "Authorization: Bearer $TOKEN" | field id)
order() { curl -s localhost:8082/api/orders -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(uuid)" -d '{"items":[{"product_id":1,"quantity":1}]}' | field id; }
pay() { curl -s -o /dev/null -w '%{http_code}\n' "$(curl -s "localhost:8083/api/payments?order_id=$1" -H "Authorization: Bearer $TOKEN" | field checkout_url)" --data-urlencode "card_number=4242 4242 4242 4242"; }
delivery() { curl -s "localhost:8085/api/deliveries?order_id=$1" -H "Authorization: Bearer $TOKEN"; }
courier() { curl -s -X PUT localhost:8086/control/scenarios/$USER_ID -H 'X-Control-Token: courier_control_local' -d "{\"courier\":\"$1\"}"; echo; }
```

Токен живёт 15 минут. Начнутся ответы `unauthorized`, выполните строки с `TOKEN` и `RIDER` ещё раз.

## 3. Слоты и адрес

```bash
courier off
ORDER=$(order); sleep 2; pay $ORDER; sleep 2
delivery $ORDER | json
ID=$(delivery $ORDER | field id)
SLOT=$(curl -s localhost:8085/api/deliveries/slots | python3 -c 'import sys,json; print([s for s in json.load(sys.stdin)["items"] if s["available"]][0]["starts_at"])')
plan() { curl -s -X PUT localhost:8085/api/deliveries/$ID/plan -H "Authorization: Bearer $TOKEN" -d "{\"slot_starts_at\":\"$SLOT\",\"address\":{\"x\":$1,\"y\":$2,\"text\":\"Palm street 7\"}}" | json; }
plan 700 300
plan 951 500
```

Сценарий `off` говорит тестовому курьеру не трогать заказы этого покупателя, дальше курьером будете вы. Первый `plan` проходит, второй отвечает `outside_delivery_zone`: зона это круг радиусом 450 вокруг магазина.

Доставку создало событие `payment.succeeded`. Сервис доставки не спрашивал о заказе ни orders, ни payments.

## 4. Курьер через gRPC

В HTTP API есть адреса и методы, а в gRPC функции: `TakeDelivery`, `StartDelivery`. Описаны они в `contracts/proto/…/courier.proto`, и по этому файлу можно сгенерировать клиент на Python. Пока хватит `grpcurl`, это curl для gRPC:

```bash
grpc() { docker run --rm -i --network fatcoconut_default fullstorydev/grpcurl:v1.9.3 -plaintext -H "authorization: Bearer $RIDER" "$@"; }
API=fatcoconut.courier.v1.CourierService
grpc delivery:50051 list
grpc delivery:50051 describe $API
grpc -d "{\"delivery_id\":\"$ID\"}" delivery:50051 $API/TakeDelivery
grpc -d "{\"delivery_id\":\"$ID\"}" delivery:50051 $API/CompleteDelivery
```

Последний вызов ответит `FailedPrecondition` с причиной `WRONG_STATUS`: курьер ещё не выехал. Вместо HTTP-кодов у gRPC свои, их шестнадцать.

Откройте этот заказ в браузере (вход: `buyer@example.com`, пароль `coconut123`) и отправьте координаты. `ReportLocation` это поток: одно соединение, много сообщений.

```bash
grpc -d "{\"delivery_id\":\"$ID\"}" delivery:50051 $API/StartDelivery
point() { echo "{\"delivery_id\":\"$ID\",\"point\":{\"x\":$1,\"y\":$2},\"recorded_at\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\"}"; }
{ point 550 450; sleep 2; point 600 400; sleep 2; point 600 400; point 650 350; } | grpc -d @ delivery:50051 $API/ReportLocation
grpc -d "{\"delivery_id\":\"$ID\"}" delivery:50051 $API/CompleteDelivery
```

В ответе на поток видно, сколько точек принято и сколько пропущено. Курьер на карте переезжает сам.

То же самое умеет Postman: New → gRPC, адрес `localhost:50051`, методы он узнает сам через reflection.

## 5. WebSocket

Обычный HTTP это вопрос и ответ. WebSocket это одно соединение, по которому сервер присылает сообщения, когда захочет. Увидеть их проще всего в браузере: откройте страницу заказа с курьером в пути, DevTools, вкладка Network, фильтр WS, запрос `live`, вкладка Messages. Первое сообщение отправляет страница, это токен. Дальше говорит только сервер: `delivery` и `location`.

Если соединения нет, страница раз в три секунды спрашивает сама. Проверить можно так: `docker compose stop redis`, а потом `docker compose start redis`.

## 6. Сбои курьера

```bash
courier nobody_home
courier lost_signal
courier auto
```

| Сценарий | Что увидит покупатель |
|---|---|
| `auto` | заказ привезли |
| `nobody_home` | курьер приехал, но никого нет, надо выбрать новое время |
| `lost_signal` | курьер остановился на полпути, через 30 секунд страница пишет, что связи нет. Администратор может забрать у него доставку |
| `off` | ничего, доставку ведёт сам тест |

Включайте сценарий до выбора времени: начатую поездку он не меняет.

## 7. Трассировка

Заказ проходит через пять сервисов и три топика Kafka. Если что-то сломалось, непонятно, где искать. Поэтому у каждого запроса есть номер, `trace_id`. Он переходит из сервиса в сервис, лежит в заголовках сообщений Kafka и пишется в каждую строку лога.

Просмотр включается отдельно, он добавляет два контейнера и около 50 МБ памяти:

```bash
docker compose -f compose.yaml -f compose.observability.yaml up -d
```

```bash
courier auto
curl -si localhost:8082/api/orders -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(uuid)" -d '{"items":[{"product_id":1,"quantity":1}]}' | grep -i x-trace-id
```

Вставьте номер в Jaeger (http://localhost:16686, поле Lookup by Trace ID): видно, как заказ дошёл до payments и до платёжного шлюза. Оплатите этот заказ в магазине и обновите страницу: добавятся вебхук, доставка и письмо.

Логи по тому же номеру: http://localhost:9428/select/vmui, запрос `trace_id:"номер"`. Только ошибки: `severity_text:ERROR`.

Тест может придумать номер сам и отправлять его во всех запросах. Тогда всё, что сделал тест, собирается под одним номером:

```bash
TRACE=$(python3 -c 'import secrets; print(secrets.token_hex(16))')
curl -s -o /dev/null localhost:8082/api/products -H "traceparent: 00-$TRACE-$(python3 -c 'import secrets; print(secrets.token_hex(8))')-01"
sleep 3
curl -s localhost:9428/select/logsql/query -d "query=trace_id:\"$TRACE\""
```

Выключить просмотр: `docker compose up -d --remove-orphans`. Номера в логах и ответах остаются, `docker compose logs | grep номер` тоже работает.

## 8. Память

Раньше контейнеры под нагрузкой занимали около 900 МБ, теперь около 400. Больше всего отдала Kafka: она рассчитана на большие серверы и по умолчанию берёт до гигабайта. Сравните сами: `docker stats --no-stream`.

Сервисы теперь собираются по очереди и с общим кешем компилятора. Сборке хватает 1,5 ГБ вместо 6,6, и после правки одного сервиса она занимает секунды.
