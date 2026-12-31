#!/bin/bash
# Создаёт по отдельной базе и пользователю на каждый сервис.
# Образ postgres выполняет этот файл один раз, при первом запуске на пустом томе.
set -euo pipefail

create_service_db() {
  local name="$1" password="$2"
  psql -v ON_ERROR_STOP=1 -v user="${name}_user" -v db="${name}_db" -v password="$password" \
    --username "$POSTGRES_USER" --dbname postgres <<'SQL'
CREATE USER :"user" WITH PASSWORD :'password';
CREATE DATABASE :"db" OWNER :"user";
REVOKE CONNECT ON DATABASE :"db" FROM PUBLIC;
SQL
}

create_service_db auth "$AUTH_DB_PASSWORD"
create_service_db orders "$ORDERS_DB_PASSWORD"
create_service_db payments "$PAYMENTS_DB_PASSWORD"
