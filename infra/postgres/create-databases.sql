-- Создаёт по отдельной базе и пользователю на каждый сервис.
-- Выполняется при каждом запуске и пропускает то, что уже есть: так новая база появится и на старом томе.
-- \getenv читает переменную окружения контейнера, поэтому паролей в файле нет.
-- \gexec выполняет строки, которые вернул запрос. Если строк нет, не выполняет ничего.
\set ON_ERROR_STOP on
\getenv auth_password AUTH_DB_PASSWORD
\getenv orders_password ORDERS_DB_PASSWORD
\getenv payments_password PAYMENTS_DB_PASSWORD
\getenv notifications_password NOTIFICATIONS_DB_PASSWORD
\getenv delivery_password DELIVERY_DB_PASSWORD

CREATE TEMP TABLE services (name text, password text);
INSERT INTO services VALUES
    ('auth', :'auth_password'),
    ('orders', :'orders_password'),
    ('payments', :'payments_password'),
    ('notifications', :'notifications_password'),
    ('delivery', :'delivery_password');

SELECT format('CREATE USER %I WITH PASSWORD %L', name || '_user', password) FROM services
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = name || '_user') \gexec

SELECT format('CREATE DATABASE %I OWNER %I', name || '_db', name || '_user') FROM services
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = name || '_db') \gexec

SELECT format('REVOKE CONNECT ON DATABASE %I FROM PUBLIC', name || '_db') FROM services \gexec
