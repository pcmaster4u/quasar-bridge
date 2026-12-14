# ИТОГ: вырезание на новой базе (ветка next-strip-rebased)

Шаги 1–5 перенесены cherry-pick'ом на `bridge-next-new`, каждый отдельным коммитом:

- ddc41af strip 1/5: AirPlay
- 0d71e97 strip 2/5: музыка, медиа, плеер
- c02a5f7 strip 3/5: веб-инструменты ассистента
- 7f4a063 strip 4/5: самообновление и голосовое восстановление
- 47b9ea5 strip 5/5: голосовое и панельное редактирование конфигурации

Шаг 6 (ChatGPT-подписка) не делался: internal/chatgpt, llm_api=chatgpt, cmd chatgpt* и их тесты на месте. MCP (assistant/mcp.go и транспорт) не тронут.

## Строки

- Go всего: 41 957 → 29 334 (−12 623, около −30 %).
- Go без тестов: 18 572 → 13 538.
- Весь diff от базы 705271c: 127 файлов, +453 / −14 001.

## Конфликты и как решены

Во всех конфликтах код новых функций сохранён, убраны только ссылки на вырезанное.

- cmd/quasar-bridge/config.go, internal/assistant/config.go: остались поля claim, assist, home_snapshot и assistant_tools.question_max_rounds (по умолчанию 2, проверка 1..5). Ключи удалённых функций (airplay, music_base_url, web*, updates, configuration) принимаются и игнорируются, старые конфиги не ломаются.
- cmd/quasar-bridge/main.go: остались configureClaim, snapshot и QuestionMaxRounds у агента. Убраны очередь музыки, веб-ридер, Updater, Recovery и Configuration.
- internal/bridge/engine.go: остались Claimer/ClaimMode и маршрут assist. Убраны Playback/Music, Configuration и маршрут diagnostics.
- internal/bridge/native.go: при ошибке маршрута assist по-прежнему отвечает «Не удалось подтвердить выполнение команды в умном доме».
- cmd/quasar-bridge/config_tools.go удалён целиком. База добавила в него только голосовые описания local_progress.watchdog_ms и question_max_rounds. Сами настройки читаются из конфига и работают, пропало лишь их голосовое редактирование.
- SIGHUP-перезагрузка переехала в runtime_config.go, как в исходном шаге 5. Новые функции (claim, assist, сторож, snapshot) настраиваются только при старте и через перезагрузку не применялись, так что ничего не потеряно. Защищённая запись конфига для выбора модели ChatGPT осталась.

## Проверка (Windows, go1.27.4)

После каждого шага `go build ./...` и `go vet ./...` чистые.

`go test ./internal/...`: assist, assistant, claim, dialogue, home, latency, llm, wire, yandex и остальные проходят. Падают те же тесты, что на базе 705271c:
- internal/bridge TestNativeSpeechOmitsURLsAndKeepsAnswer (известный);
- internal/chatgpt: 16 тестов, проверка прав файлов (0600) и symlink, на Windows не работает;
- internal/journal TestRotationPrivacyAndFailedReload: права файла журнала;
- internal/update падал на базе (5 тестов), теперь этого кода нет.

`go test ./cmd/...`: падают 8 ChatGPT-тестов с «cannot read protected ChatGPT credentials», та же проверка прав. На базе они падают так же, плюс там падали 2 теста редактирования конфигурации (удалены в шаге 5). scripts/kuyase/control проходит.

Новых сбоев нет.

## Что не сделано или не проверено

- На колонке (Linux) не запускалось. Панель (JS/HTML) в браузере не открывалась.
- Не пушил.
