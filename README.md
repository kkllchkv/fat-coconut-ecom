# FatCoconut

Учебный интернет-магазин напитков из кокосовой воды. Он служит объектом тестирования для фреймворка на Python (pytest, Playwright).

- [contracts/](contracts/README.md): API и события
- [docs/stage-1-compose.md](docs/stage-1-compose.md): задание этапа 1
- [docs/stage-2-auth.md](docs/stage-2-auth.md): авторизация руками, пошаговые команды
- [docs/stage-2-orders.md](docs/stage-2-orders.md): заказ и события Kafka руками
- [docs/stage-2-payments.md](docs/stage-2-payments.md): оплата и сбои шлюза руками
- `services/auth`: регистрация, вход и выдача JWT, на Go
- `services/orders`: каталог, заказы и события Kafka, на Go
- `services/payments`: платежи, вебхуки и сверка со шлюзом, на Go
- `services/gateway`: тестовый платёжный шлюз с управляемыми сбоями, на Go
- `web/`: интерфейс на React и nginx, единый вход в магазин
- `infra/`: скрипты подготовки PostgreSQL и Kafka
