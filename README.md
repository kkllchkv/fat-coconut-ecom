# FatCoconut

Учебный интернет-магазин напитков из кокосовой воды. Он служит объектом тестирования для фреймворка на Python (pytest, Playwright).

- [docs/requirements.md](docs/requirements.md): бизнесовые и технические требования, по ним пишутся тесты
- [contracts/](contracts/README.md): API и события
- [docs/stage-1-compose.md](docs/stage-1-compose.md): задание этапа 1
- [docs/stage-2-auth.md](docs/stage-2-auth.md): авторизация руками, пошаговые команды
- [docs/stage-2-orders.md](docs/stage-2-orders.md): заказ и события Kafka руками
- [docs/stage-2-payments.md](docs/stage-2-payments.md): оплата и сбои шлюза руками
- [docs/stage-2-extras.md](docs/stage-2-extras.md): админка, возвраты, промокоды, письма и Redis руками
- [docs/stage-2-delivery.md](docs/stage-2-delivery.md): доставка, gRPC, WebSocket, трассировка и логи руками
- `services/auth`: регистрация, вход, сброс пароля и выдача JWT, на Go
- `services/orders`: каталог, корзина, промокоды, отзывы и заказы, на Go
- `services/payments`: платежи, возвраты, вебхуки и сверка со шлюзом, на Go
- `services/notifications`: письма об оплате, возврате, доставке и сбросе пароля, на Go
- `services/delivery`: доставка, слоты и карта, gRPC для курьеров и тестовый курьер, на Go
- `services/gateway`: тестовый платёжный шлюз с управляемыми сбоями, на Go
- `web/`: интерфейс и админка на React и nginx, единый вход в магазин
- `infra/`: скрипты подготовки PostgreSQL и Kafka

## Запуск

```bash
docker compose up -d --build
```

Магазин откроется на http://localhost:8080. Вместе с трассировкой и поиском по логам:

```bash
docker compose -f compose.yaml -f compose.observability.yaml up -d --build
```

Контейнеры магазина под нагрузкой занимают около 400 МБ памяти, трассировка добавляет около 50 МБ. Сборка сервисов занимает до 1,5 ГБ, поэтому на маленьком сервере лучше запускать готовые образы.
