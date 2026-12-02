# Проверка конкретной версии

Порядок сверён с кодом 2 декабря 2026 года. Запишите SHA и результаты в MR.
Нужны Docker/Compose v2 и Node24 для host-сценариев. Без Docker backend
требует Go 1.26 или новее; эталонный Dockerfile использует Go 1.26.11.
CI/CD и GitLab Runner по регламенту не используются.

## Отдельный стенд

API-сценарии создают работы, меняют показания, тарифы и права. Не запускайте
их на общем сайте или на БД, данные которой нужно сохранить. Новый проект
должен иметь отдельные порт и тома. Не переиспользуйте уже изменённую БД
как чистую; для повторения начального сценария выберите новое имя проекта.

Создайте игнорируемый файл `.local/acceptance.env` с тестовой конфигурацией:

```dotenv
PORT=18092
DB_PASSWORD=PostCode-db-test-only!
DEMO_PASSWORD=PostCode-demo1!
ARCHIVE_DEMO_PASSWORD=PostCode-archive-test-only!
YANDEX_API_KEY=
YANDEX_FOLDER_ID=
YANDEX_MAPS_TILES_KEY=
YANDEX_MAPS_TILES_REFERER=
ASSISTANT_MODELS_JSON=
ASSISTANT_API_KEY=
ASSISTANT_ALLOWED_ORIGINS=http://host.docker.internal:19101
```

Это реквизиты одноразового тестового проекта, не пример настроек публичной
VM. Переменные уже заданного окружения имеют приоритет над env-файлом:
перед запуском убедитесь, что не наследуются рабочие ключи или другой PORT.

```sh
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final --profile checks build
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final up -d --wait
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final ps
curl -fsS http://127.0.0.1:18092/health
```

## Сборка, контракты и расчёты

В корне проекта:

```sh
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final --profile checks run --rm contracts npm run check:contracts
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final --profile checks run --rm contracts npm run test:unit
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final --profile checks run --rm -e ANALYTICS_DB_TEST=1 metering-check sh -c 'go vet -p 2 ./... && go test -p 2 -v ./...'
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final --profile checks run --rm metering-check go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
python -m unittest discover -s scripts -p 'test_*.py'
```

Используйте `sh -c`, а не login-оболочку `sh -lc`: последняя может убрать Go
из PATH образа. Сервис metering-check передаёт путь архива и реквизиты
отдельной PostgreSQL. Без Docker `go test ./...` запускается из backend;
для полного архивного теста исходный ZIP должен находиться в корне репозитория.

Проверка npm-зависимостей: в контейнере contracts выполните `npm audit`.
Успех сканера означает отсутствие известных ему findings, а не полное
доказательство безопасности. Для govulncheck отдельно разбирайте применимость
и не выдавайте статическую достижимость за подтверждённую атаку.

## Сквозные host-сценарии и порядок

Установите зависимости командой `npm ci` в frontend. В окружении терминала
задайте `API_URL=http://127.0.0.1:18092/api/v1`, `DEMO_PASSWORD` и
`ARCHIVE_DEMO_PASSWORD` из тестового env-файла. Для PowerShell это, например,
`$env:API_URL='http://127.0.0.1:18092/api/v1'`; для sh — `export API_URL=...`.
Не выводите реальные ключи или пароли в журнал.

Выполняйте из корня по порядку:

```sh
node contracts/assistant-territory-smoke.mjs
node contracts/report261-smoke.mjs
node contracts/smoke.mjs --workflow
node contracts/analytics-smoke.mjs
node contracts/operations-smoke.mjs
node contracts/assistant-smoke.mjs
node contracts/assistant-chats-smoke.mjs
node contracts/assistant-workspace-smoke.mjs
node contracts/assistant-agent-smoke.mjs
node contracts/custom-fields-smoke.mjs
node contracts/recommendation-smoke.mjs
```

Территориальная проверка идёт первой: workflow намеренно отзывает доступ
network-city. `report261-smoke` сравнивает экспорт с текущим погодным API,
включая ноль, неполные данные, область доступа и неверные параметры.
`assistant-agent-smoke` временно поднимает локальный HTTP/SSE-сервер на 19101
без реального ключа. Он проверяет инструменты, историю и подтверждения,
затем восстанавливает настройки; это не живая LLM и не продуктовый fallback.
Для него порт 19101 должен быть свободен и доступен приложению из Docker.

После этих сценариев перезапустите только проверочное приложение и дождитесь
готовности, затем проверьте поля. Одна завершившаяся команда restart ещё
не означает, что HTTP-сервер принимает запросы.

```sh
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final restart app
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final up -d --wait
node contracts/custom-fields-smoke.mjs --after-restart
```

Административный сценарий отзывает права сотрудника и менеджера, поэтому
запускается последним. После него не повторяйте исходные сценарии с теми же
учётными записями как будто права ещё не изменялись.

```sh
node contracts/admin-smoke.mjs
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final restart app
docker compose --env-file .local/acceptance.env -p postcode-acceptance-final up -d --wait
node contracts/admin-smoke.mjs --after-restart
node contracts/analytics-smoke.mjs --after-admin
```

Остановите только тестовый проект командой Compose stop, сохранив тома для
разбора ошибок. Удаляйте его тома лишь когда убедились, что они одноразовые
и не содержат нужных данных.

## Приёмка, которую не заменяют эти команды

На том же SHA нужны клиентские сценарии PROJECT_CONTEXT.md §6, desktop и
390 px, актуальные Chrome/Edge/Firefox/Яндекс Браузер, скачивание файлов и
работа диалогов при переходах. Фиксируйте фактически пройденное и ограничения
подключения; старый успешный прогон не подтверждает новый интерфейс.

С живой разрешённой моделью отдельно проверяются потоковый ответ, уточнение
по истории, основания, права, отказ/тайм-аут и подтверждение подготовленного
действия на синтетической БД. Реальные ключи передаются только серверу.
Результат локального тестового провайдера не заменяет эту приёмку.

Фактические SHA/образ, резерв и проверки общей VM фиксирует выполняющий
выкладку участник. Совпадение frontend-файла не доказывает версию backend.
Правила обновления и сохранения томов — в AGENTS.md.
