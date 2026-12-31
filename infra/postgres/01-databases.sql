-- Создаёт по отдельной базе и пользователю на каждый сервис.
-- Образ postgres выполняет этот файл один раз, при первом запуске на пустом томе.
-- \getenv читает переменную окружения контейнера, поэтому паролей в файле нет.
\set ON_ERROR_STOP on
\getenv auth_password AUTH_DB_PASSWORD
\getenv orders_password ORDERS_DB_PASSWORD
\getenv payments_password PAYMENTS_DB_PASSWORD

CREATE USER auth_user WITH PASSWORD :'auth_password';
CREATE DATABASE auth_db OWNER auth_user;
REVOKE CONNECT ON DATABASE auth_db FROM PUBLIC;

CREATE USER orders_user WITH PASSWORD :'orders_password';
CREATE DATABASE orders_db OWNER orders_user;
REVOKE CONNECT ON DATABASE orders_db FROM PUBLIC;

CREATE USER payments_user WITH PASSWORD :'payments_password';
CREATE DATABASE payments_db OWNER payments_user;
REVOKE CONNECT ON DATABASE payments_db FROM PUBLIC;
