# Этап 1: пишем compose.yaml

Цель: одной командой поднять PostgreSQL с тремя базами и Kafka с четырьмя топиками. Файл `compose.yaml` в корне проекта пишете вы. Скрипты в `infra/` уже готовы.

## Перед началом

Нужен Docker Desktop. Проверьте в терминале:

```bash
docker version
docker compose version
```

В выводе `docker version` должны быть обе части: Client и Server. Если Server нет, Docker Desktop не запущен.

```bash
cd ~/Desktop/fat_coconut_ecom
cp .env.example .env
```

Compose сам читает `.env` и подставляет значения вместо `${ИМЯ}`.

## Шаг 1. PostgreSQL

Создайте `compose.yaml` и опишите сервис `postgres`:

| Что | Значение | Зачем |
|---|---|---|
| `name` (верхний уровень) | `fatcoconut` | Префикс имён контейнеров, сети и томов |
| `image` | `postgres:18` | Версию фиксируем, `latest` однажды сломает проект |
| `environment` | `POSTGRES_USER: postgres` и четыре пароля из `.env` | Их читают образ и наш скрипт |
| `ports` | `127.0.0.1:5432:5432` | Слева адрес и порт Mac, справа порт контейнера |
| `volumes` | том `postgres-data` в `/var/lib/postgresql` | Данные переживут удаление контейнера |
| `healthcheck` | `pg_isready -h 127.0.0.1 -U postgres` | «Запущен» ещё не значит «готов» |

> Сейчас базы создаёт отдельный одноразовый контейнер `postgres-init`. Он запускается каждый раз и добавляет только недостающее, поэтому новая база появляется и в старом томе.

Именованный том надо ещё раз объявить в разделе `volumes` на верхнем уровне файла.

В старых статьях том подключают в `/var/lib/postgresql/data`. Начиная с PostgreSQL 18 образ ждёт том уровнем выше.

Проверка:

```bash
docker compose config                 # файл после подстановки переменных
docker compose up -d
docker compose ps                     # ждём статус healthy
docker compose exec postgres psql -U postgres -c '\l'
```

В списке должны быть `auth_db`, `orders_db` и `payments_db`. Теперь проверьте, что чужая база закрыта. Здесь нужна ошибка `permission denied`:

```bash
docker compose exec postgres psql -U auth_user -d orders_db -c 'select 1'
```

<details><summary>Подсказка: как выглядит healthcheck</summary>

```yaml
healthcheck:
  test: ["CMD-SHELL", "команда"]
  interval: 5s
  timeout: 3s
  retries: 20
```
</details>

<details><summary>Баз нет в списке</summary>

Скрипт выполняется только на пустом томе. Если вы сначала запустили контейнер без скрипта, удалите том и начните заново: `docker compose down -v`. Флаг `-v` стирает данные.
</details>

<details><summary>Порт 5432 занят</summary>

На Mac уже работает другой PostgreSQL. Поменяйте левый порт: `127.0.0.1:5433:5432`.
</details>

## Шаг 2. Kafka

Сервис `kafka`, образ `apache/kafka:4.4.0`, порт `127.0.0.1:9092:9092`, том `kafka-data` в `/var/lib/kafka/data`. Настройки возьмите готовые:

```yaml
environment:
  KAFKA_NODE_ID: 1
  KAFKA_PROCESS_ROLES: broker,controller
  KAFKA_LISTENERS: INTERNAL://:29092,EXTERNAL://:9092,CONTROLLER://:9093
  KAFKA_ADVERTISED_LISTENERS: INTERNAL://kafka:29092,EXTERNAL://localhost:9092
  KAFKA_LISTENER_SECURITY_PROTOCOL_MAP: INTERNAL:PLAINTEXT,EXTERNAL:PLAINTEXT,CONTROLLER:PLAINTEXT
  KAFKA_INTER_BROKER_LISTENER_NAME: INTERNAL
  KAFKA_CONTROLLER_LISTENER_NAMES: CONTROLLER
  KAFKA_CONTROLLER_QUORUM_VOTERS: 1@kafka:9093
  KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR: 1
  KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR: 1
  KAFKA_TRANSACTION_STATE_LOG_MIN_ISR: 1
  KAFKA_AUTO_CREATE_TOPICS_ENABLE: "false"
  KAFKA_LOG_DIRS: /var/lib/kafka/data
```

Что здесь стоит понять:

- **Брокер** хранит партиции и обслуживает клиентов. **Контроллер** хранит сведения о кластере и назначает лидеров партиций. У нас один процесс совмещает обе роли. Раньше сведения о кластере хранил ZooKeeper, теперь это делает сама Kafka в режиме KRaft.
- **Два адреса для клиентов.** Клиент подключается к брокеру, а тот в ответ называет адрес, по которому работать дальше. Это `advertised.listeners`. Тестам на Mac нужен `localhost:9092`, а сервисам в контейнерах нужен `kafka:29092`, потому что внутри контейнера `localhost` означает сам контейнер.
- **Все `REPLICATION_FACTOR` равны 1**, потому что брокер один. Держать копии негде.
- **Автосоздание топиков выключено**, чтобы опечатка в имени давала ошибку, а не новый топик.

Для healthcheck подойдёт команда, которая спрашивает брокера:

```
/opt/kafka/bin/kafka-cluster.sh api-versions --bootstrap-server localhost:9092
```

Она запускает Java и работает дольше `pg_isready`, поэтому поставьте `timeout: 10s`.

## Шаг 3. Топики

Добавьте сервис `kafka-init` с тем же образом. Он выполняет `infra/kafka/create-topics.sh` и завершается.

- Папку `./infra/kafka` подключите в `/scripts`, только чтение.
- Команда: `bash /scripts/create-topics.sh`.
- Он должен стартовать после того, как `kafka` станет healthy. Одного `depends_on: [kafka]` мало: так Compose дождётся только запуска контейнера.

<details><summary>Подсказка: depends_on с условием</summary>

```yaml
depends_on:
  kafka:
    condition: service_healthy
```
</details>

Проверка:

```bash
docker compose up -d
docker compose ps -a                  # kafka-init: Exited (0)
docker compose logs kafka-init        # четыре топика
docker compose exec kafka /opt/kafka/bin/kafka-topics.sh \
  --bootstrap-server localhost:9092 --describe --topic orders.events
```

В описании топика найдите `Leader`, `Replicas` и `Isr`. Сейчас везде стоит 1: единственный брокер хранит единственную копию. На этапе 6 брокеров станет три.

## Шаг 4. Сообщение туда и обратно

```bash
echo 'order-1:hello' | docker compose exec -T kafka \
  /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server localhost:9092 \
  --topic orders.events --reader-property parse.key=true --reader-property key.separator=:

docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh \
  --bootstrap-server localhost:9092 --topic orders.events --from-beginning \
  --max-messages 1 --formatter-property print.key=true --formatter-property print.partition=true
```

Затем проверьте тома: выполните `docker compose down`, снова `docker compose up -d` и прочитайте сообщение ещё раз. Оно должно остаться. После `docker compose down -v` его не будет, и это хороший способ убрать тестовый мусор перед этапом 2.

## Команды, которые пригодятся

| Команда | Что делает |
|---|---|
| `docker compose up -d` | Создать и запустить всё в фоне |
| `docker compose ps -a` | Состояние, включая завершённые контейнеры |
| `docker compose logs -f kafka` | Следить за логом |
| `docker compose exec postgres bash` | Зайти внутрь контейнера |
| `docker compose down` | Удалить контейнеры и сеть, данные остаются |
| `docker compose down -v` | То же и удалить тома с данными |
| `docker system df` | Сколько места занимает Docker |

## Готово, когда

- [ ] После `docker compose down -v` и `docker compose up -d` поднимаются обе системы.
- [ ] Есть три базы, и `auth_user` не попадает в `orders_db`.
- [ ] Есть четыре топика, у основных по три партиции.
- [ ] Сообщение переживает `down` и `up`.

Проверьте себя, как на собеседовании:

1. Чем образ отличается от контейнера и что остаётся после `docker compose down`?
2. Почему сервис в контейнере не подключится к Kafka по `localhost:9092`?
3. Чем «контейнер запущен» отличается от «контейнер healthy»?
4. Что делает контроллер в Kafka, а что брокер?

Когда закончите, напишите в чат: я посмотрю ваш `compose.yaml` и ответы, если захотите их обсудить.
