#!/bin/bash
# Создаёт топики. Повторный запуск безопасен: существующие топики пропускаются.
set -euo pipefail

BOOTSTRAP="${KAFKA_BOOTSTRAP:-kafka:29092}"

create_topic() {
  /opt/kafka/bin/kafka-topics.sh --bootstrap-server "$BOOTSTRAP" \
    --create --if-not-exists --topic "$1" --partitions "$2" --replication-factor 1
}

create_topic orders.events 3
create_topic payments.events 3
create_topic users.events 3
create_topic delivery.events 3
create_topic orders.events.dlq 1
create_topic payments.events.dlq 1
create_topic notifications.dlq 1
create_topic delivery.dlq 1

/opt/kafka/bin/kafka-topics.sh --bootstrap-server "$BOOTSTRAP" --list
