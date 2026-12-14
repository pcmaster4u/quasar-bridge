# Задача B — итог 14.12.2026 (lab)

Рабочая папка: `C:\Projects\qb-wt\claim`, ветка worktree `next-claim`.
Исходный статус был чистым. Работы с NAS/колонками и push не было.

Сделано: пакет `internal/claim` (Claimer, нормализация/ключ 5 с,
HTTP fail-open 300 мс, защищённый handler с TTL 10 с), бинарь `cmd/qb-claim`,
конфиг и две врезки native (локальный маршрут и fallback). Новая логика в
новых файлах; существующий Go-код изменён на 18 строк добавлений.
Настройки/ограничения: `docs/next/claim.md`, карта кода добавлена в README.
По умолчанию off; для первой живой проверки использовать observe.
Enforce до проверки опасен: эвристический владелец может отличаться от
выбранной Яндексом колонки; на границе временных окон возможны пропуски.

Проверено на Go 1.27.4 (`C:\Program Files\Go\bin` добавлен в PATH команд):

- `go test ./internal/claim ./cmd/qb-claim` — успешно.
- `go test ./cmd/quasar-bridge -run '^TestClaimConfiguration$'` — успешно.
- `go test ./internal/bridge -skip '^TestNativeSpeechOmitsURLsAndKeepsAnswer$'`
  — успешно, включая новые тесты observe/enforce/Home/fallback/отмены.
- `go build ./...` — успешно.
- `go vet ./internal/claim ./internal/bridge ./cmd/qb-claim ./cmd/quasar-bridge`
  — успешно.
- `git diff --check` — успешно.
- Полный `go test ./internal/...` падает на известном speech-тесте bridge;
  в неизменённых chatgpt — Windows file permissions/symlink, journal —
  проверка Unix-прав `0600` (Windows показывает `-rw-rw-rw-`).
  Вывод сохранён в `.tmp/internal-tests.log` (не включать в git).

Осталось: живая проверка observe, затем отдельное решение о enforce.
Коммит не создан: `git add` вернул Permission denied при создании
`C:/Projects/quasar-bridge/.git/worktrees/claim/index.lock` (gitdir вне writable
root). Внешнюю проектную память `~/claude-shared/memory/project_yandex_mini_root.md`
обновить нельзя по той же границе записи; эта заметка — передача для Claude.

Когда запись в gitdir доступна, добавить только README, `docs/next/claim*.md`,
`cmd/qb-claim/main.go`, `cmd/quasar-bridge/{claim.go,claim_test.go,config.go,main.go}`,
`internal/claim/{claim.go,claim_test.go,server.go}`,
`internal/bridge/{claim.go,claim_test.go,engine.go,native.go}`.
Коммит (без push):

```text
Add shared phrase claims with observe and enforce modes

Co-Authored-By: GPT
```
