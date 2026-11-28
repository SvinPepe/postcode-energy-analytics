## Что изменено
- Модуль: <!-- № 1 registry / № 2 metering / № 3 analytics / № 4 operations / contracts -->
- Связанная задача / Issue: #
- SHA проверенного коммита:
- Локальные проверки и результат:

## Чек-лист перед слиянием в `main`
- [ ] Изменения не ломают сценарий А/Б и существующие контракты
- [ ] Если менялся API — обновлены `contracts/openapi.yaml`, `contracts/examples/*` и `contracts/check.mjs`
- [ ] Пройдены `go vet ./...` и `go test -v ./...` в `backend/`
- [ ] Пройдены `npm run check:contracts`, `npm run test:unit` и `npm run build` в `frontend/`
- [ ] Изменения запуска, БД, ролей или сквозного сценария проверены на чистой локальной БД через `test:api -- --workflow` и `metering-check`
- [ ] Согласовано с владельцами затронутых соседних модулей
