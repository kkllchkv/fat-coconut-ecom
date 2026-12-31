# Авторизация руками

Здесь можно за несколько минут пощупать, как работают токены. Нужен запущенный `auth`: `docker compose up -d --build`. Команды выполняйте по порядку в одном окне терминала.

## Два токена

| | Access-токен | Refresh-токен |
|---|---|---|
| Что это | JWT с подписью | Случайная строка |
| Живёт | 15 минут | 30 дней |
| Зачем | Показывать при каждом запросе | Получать новый access без пароля |
| Кто проверяет | Любой сервис, по публичному ключу, без базы | Только auth, по базе |
| Можно отозвать | Нет, только дождаться конца срока | Да, удалив запись в базе |

## 1. Регистрация

```bash
curl -i localhost:8081/api/auth/register -d '{"email":"buyer@example.com","password":"coconut123"}'
```

Ответ `201`. Повторите ту же команду, и придёт `409`: email занят.

## 2. Вход

```bash
curl -i -c /tmp/fc-cookies localhost:8081/api/auth/login -d '{"email":"buyer@example.com","password":"coconut123"}'
```

В теле ответа лежит `access_token`, а в заголовке `Set-Cookie` лежит `refresh_token`. `HttpOnly` там значит, что JavaScript на странице эту cookie не прочитает. Флаг `-c` сохраняет cookie в файл, как это делает браузер.

Положите access-токен в переменную:

```bash
TOKEN=$(curl -s -c /tmp/fc-cookies localhost:8081/api/auth/login -d '{"email":"buyer@example.com","password":"coconut123"}' | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])')
echo $TOKEN
```

## 3. Что внутри токена

Токен состоит из трёх частей через точку: заголовок, данные, подпись. Первые две просто закодированы в base64, их прочитает кто угодно:

```bash
python3 -c 'import sys,base64; [print(base64.urlsafe_b64decode(p + "=" * (-len(p) % 4)).decode()) for p in sys.argv[1].split(".")[:2]]' $TOKEN
```

`sub` это id пользователя, `exp` время, когда токен истечёт. Отсюда правило: секретов в JWT не кладут.

## 4. Запрос с токеном и без

```bash
curl -i localhost:8081/api/auth/me -H "Authorization: Bearer $TOKEN"
curl -i localhost:8081/api/auth/me
```

Сначала `200` и ваш профиль, потом `401`.

## 5. Пробуем подделать

Подменим в токене id пользователя, а подпись оставим старую:

```bash
FAKE=$(python3 -c 'import sys,json,base64; h,p,s=sys.argv[1].split("."); d=json.loads(base64.urlsafe_b64decode(p+"="*(-len(p)%4))); d["sub"]="00000000-0000-0000-0000-000000000000"; print(h+"."+base64.urlsafe_b64encode(json.dumps(d).encode()).decode().rstrip("=")+"."+s)' $TOKEN)
curl -i localhost:8081/api/auth/me -H "Authorization: Bearer $FAKE"
```

`401`. Прочитать токен может любой, а изменить нельзя: подпись посчитана для старых данных, а новую без приватного ключа не сделать.

## 6. Обновление токена

```bash
cp /tmp/fc-cookies /tmp/fc-cookies-old
curl -i -X POST -b /tmp/fc-cookies -c /tmp/fc-cookies localhost:8081/api/auth/refresh
sleep 11
curl -i -X POST -b /tmp/fc-cookies-old localhost:8081/api/auth/refresh
```

Первый запрос даёт новую пару токенов. Второй идёт со старой cookie и получает `401`: refresh-токен одноразовый. Пауза нужна потому, что ещё 10 секунд старый токен работает. Иначе быстрая двойная перезагрузка страницы, когда ответ с новой cookie потерялся, выкидывала бы из аккаунта. Если его украдут, пользоваться им одновременно с вами не выйдет.

## 7. Выход и сюрприз

```bash
curl -i -X POST -b /tmp/fc-cookies -c /tmp/fc-cookies localhost:8081/api/auth/logout
curl -i -X POST -b /tmp/fc-cookies localhost:8081/api/auth/refresh
curl -i localhost:8081/api/auth/me -H "Authorization: Bearer $TOKEN"
```

Выход прошёл, обновить токен больше нельзя, но `/me` со старым access-токеном **всё ещё отвечает 200**. Это не баг, а цена JWT: сервис проверяет подпись и срок и не спрашивает базу, вышли ли вы. Поэтому access-токен и живёт всего 15 минут. На собеседованиях про это спрашивают часто.

## 8. Как токен истекает

```bash
ACCESS_TOKEN_TTL=20s docker compose up -d --wait auth
TOKEN=$(curl -s localhost:8081/api/auth/login -d '{"email":"buyer@example.com","password":"coconut123"}' | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])')
curl -i localhost:8081/api/auth/me -H "Authorization: Bearer $TOKEN"
sleep 21
curl -i localhost:8081/api/auth/me -H "Authorization: Bearer $TOKEN"
```

Сначала `200`, через 20 секунд `401`. Верните обычный срок:

```bash
docker compose up -d --wait auth
```

## 9. Что лежит в базе

```bash
docker compose exec postgres psql -U postgres -d auth_db -c 'select email, password_hash from users' -c 'select user_id, expires_at from refresh_tokens'
```

Пароля в базе нет, только bcrypt-хеш. Refresh-токены тоже хранятся хешами: украв базу, войти по ним нельзя.
