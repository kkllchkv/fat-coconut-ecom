# Заказ и события руками

Здесь вы оформите заказ, увидите его событие в Kafka и сыграете роль сервиса `payments`: отправите событие вместо него. Нужны запущенные контейнеры: `docker compose up -d --build`. Команды выполняйте по порядку в одном окне терминала.

```
вы ──POST /api/orders──▶ orders ──order.created──▶ Kafka
                           ▲                         │
                           └──payment.succeeded──────┘
                              (отправите вы)
```

## 1. Вход и каталог

```bash
curl -s localhost:8081/api/auth/register -d '{"email":"coco@example.com","password":"coconut123"}'
TOKEN=$(curl -s localhost:8081/api/auth/login -d '{"email":"coco@example.com","password":"coconut123"}' | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])')
curl -s localhost:8082/api/products/1 | python3 -m json.tool --no-ensure-ascii
```

Токен выдал `auth`, а примет его `orders`: он проверит подпись публичным ключом и ни о чём не спросит `auth`. Запомните `available`, это остаток.

## 2. Заказ

```bash
KEY=$(python3 -c 'import uuid; print(uuid.uuid4())')
curl -i localhost:8082/api/orders -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $KEY" -d '{"items":[{"product_id":1,"quantity":2}]}'
```

Ответ `201`, статус `PENDING_PAYMENT`. Выполните вторую команду ещё раз: придёт `200` и **тот же** заказ. Так `Idempotency-Key` спасает от двойного заказа, если покупатель нажал кнопку дважды.

Сохраните id заказа и посмотрите остаток, он уменьшился на 2:

```bash
ORDER=$(curl -s localhost:8082/api/orders -H "Authorization: Bearer $TOKEN" | python3 -c 'import sys,json; print(json.load(sys.stdin)["items"][0]["id"])')
curl -s localhost:8082/api/products/1 | python3 -c 'import sys,json; print(json.load(sys.stdin)["available"])'
```

## 3. Событие в Kafka

```bash
docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server localhost:9092 --topic orders.events --from-beginning --timeout-ms 5000 --formatter-property print.key=true --formatter-property print.partition=true
```

Найдите строку с вашим `$ORDER`: это ключ сообщения. Через 5 секунд команда завершится сама с сообщением о таймауте, так и задумано. Если на этапе 1 вы отправляли `hello`, оно тоже покажется.

## 4. Сыграем payments: оплата не прошла

Сообщим, что карту отклонили, причём отправим одно событие **два раза**:

```bash
EVENT=$(python3 -c 'import uuid,json,sys; print(json.dumps({"event_id":str(uuid.uuid4()),"event_type":"payment.failed","version":1,"occurred_at":"2027-01-01T00:00:00Z","data":{"order_id":sys.argv[1],"payment_id":str(uuid.uuid4()),"reason":"card_declined"}}))' $ORDER)
printf '%s|%s\n%s|%s\n' "$ORDER" "$EVENT" "$ORDER" "$EVENT" | docker compose exec -T kafka /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server localhost:9092 --topic payments.events --reader-property parse.key=true --reader-property 'key.separator=|'
sleep 2
curl -s localhost:8082/api/orders/$ORDER -H "Authorization: Bearer $TOKEN" | python3 -c 'import sys,json; print(json.load(sys.stdin)["status"])'
curl -s localhost:8082/api/products/1 | python3 -c 'import sys,json; print(json.load(sys.stdin)["available"])'
docker compose logs orders | grep 'событие обработано'
```

Заказ стал `PAYMENT_FAILED`, а остаток вернулся ровно на 2, а не на 4. В логе видно оба события: у первого `"applied":true`, у второго `false`. Сервис запомнил `event_id` в таблице `processed_events` и дубль пропустил.

## 5. Битое сообщение

```bash
echo "$ORDER|это не JSON" | docker compose exec -T kafka /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server localhost:9092 --topic payments.events --reader-property parse.key=true --reader-property 'key.separator=|'
sleep 2
docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server localhost:9092 --topic payments.events.dlq --from-beginning --timeout-ms 5000 --formatter-property print.headers=true
```

Сообщение ушло в DLQ, и в заголовке `error` написано почему. Очередь при этом не остановилась.

## 6. Kafka упала

```bash
docker compose stop kafka
curl -s localhost:8082/api/orders -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(python3 -c 'import uuid; print(uuid.uuid4())')" -d '{"items":[{"product_id":2,"quantity":1}]}'
docker compose exec postgres psql -U postgres -d orders_db -c 'select key, sent_at from outbox order by id desc limit 1'
docker compose up -d --wait kafka
sleep 10
docker compose exec postgres psql -U postgres -d orders_db -c 'select key, sent_at from outbox order by id desc limit 1'
```

Заказ принят даже без Kafka: событие подождало в таблице `outbox` с пустым `sent_at` и ушло, когда брокер вернулся. Это паттерн transactional outbox, о нём любят спрашивать на собеседованиях.
