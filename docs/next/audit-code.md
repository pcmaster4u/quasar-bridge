Проверена `refusal-streamed`, HEAD `2aedfa8`. Это статический разбор: без запуска тестов и обращения к колонкам. Файлы не менял; существующее изменение `.gitignore` не трогал.

**1. Тайм-аут без аудио: защита есть, но сама зависит от облака**

- `local_progress` включается **после выбора локального маршрута**, через `after_ms`: [native.go:650](/C:/Projects/quasar-bridge/internal/bridge/native.go:650), [progress.go:23](/C:/Projects/quasar-bridge/internal/bridge/progress.go:23).
- «Фраза-заглушка» сейчас беззвучная: мост отправляет потоковый `AliceResponse` с `tts_play_placeholder`, пустые deferred-куски и `TtsGenerate("а")`. Речь «а» отбрасывается; синтез нужен для настоящих Opus-заголовков: [progress.go:96](/C:/Projects/quasar-bridge/internal/bridge/progress.go:96), [native.go:479](/C:/Projects/quasar-bridge/internal/bridge/native.go:479).
- После успешного закрытия начального синтеза мост оставляет аудиопоток открытым и каждые **100 мс** добавляет тишину. Отдельно идут пустые deferred-куски с настроенным интервалом: [native.go:381](/C:/Projects/quasar-bridge/internal/bridge/native.go:381), [progress.go:270](/C:/Projects/quasar-bridge/internal/bridge/progress.go:270).
- Если `TtsSpeak` отсутствует, есть ещё **две попытки через 1,5 с**, первый ответ побеждает: [native.go:122](/C:/Projects/quasar-bridge/internal/bridge/native.go:122), [progress.go:123](/C:/Projects/quasar-bridge/internal/bridge/progress.go:123). Но готовый ответ всё равно ждёт `progressAudioDone`; без успешного синтеза ожидание заканчивается лишь отменой/дедлайном: [progress.go:228](/C:/Projects/quasar-bridge/internal/bridge/progress.go:228).

**Корень:** пустые управляющие сообщения не заменяют запуск аудиоплеера. Начало и финальная озвучка зависят от Яндекса.

«Пустой конверт» облачного ответа — отдельный провал: отсутствие текста не считается отказом, сторожа отсутствующих продолжений нет: [native.go:510](/C:/Projects/quasar-bridge/internal/bridge/native.go:510). Он сам по себе не включает GPT.

**Вердикт:** зависания, сторож и восстановление **можно исправить в коде**. Сам тайм-аут колонки и недоступность облачного TTS — **ограничение прошивки/облачного протокола**; повторы не дают гарантии.

**2. Отказ Алисы → GPT: распознаётся ограниченный текстовый шаблон**

- Проверяется обычный `AliceResponse` либо **первый непустой** `DeferredAliceResponse`: [native.go:511](/C:/Projects/quasar-bridge/internal/bridge/native.go:511).
- Это не произвольный поиск маркера: после удаления вводных вроде «Честно —» требуется **префикс И совпадение `contains_any`**: [routing.go:335](/C:/Projects/quasar-bridge/internal/bridge/routing.go:335). Стандартный словарь: [routing.go:156](/C:/Projects/quasar-bridge/internal/bridge/routing.go:156).
- При совпадении `p.local=true` сразу подавляет дальнейшие события облачного ответа; его `TtsSpeak` блокирует соответствующее аудио: [native.go:500](/C:/Projects/quasar-bridge/internal/bridge/native.go:500), [native.go:533](/C:/Projects/quasar-bridge/internal/bridge/native.go:533).
- **Фактический `CancelRequest` облаку отправляется только после завершения GPT**, перед заменяющим ответом. Ошибка отмены игнорируется: [native.go:541](/C:/Projects/quasar-bridge/internal/bridge/native.go:541), [native.go:554](/C:/Projects/quasar-bridge/internal/bridge/native.go:554).

Не ловятся: «Да правда не в курсе», «Не нашла подходящих устройств» со стандартным словарём; отказ, разбитый между кусками; отказ после первого содержательного куска; пустой ответ. Подмена намеренно запрещена после `TtsSpeak` и при любых директивах, кроме placeholder: [native.go:519](/C:/Projects/quasar-bridge/internal/bridge/native.go:519), [native.go:843](/C:/Projects/quasar-bridge/internal/bridge/native.go:843).

**Корень:** предположение, что первый содержательный кусок уже содержит достаточную формулировку отказа. Дополнительно fallback **вообще не запускает progress**, поэтому долгое ожидание GPT снова попадает под тайм-аут.

**Вердикт:** детектор, раннюю отмену и ожидание **можно исправить в коде**. Безопасно отозвать уже начавшую звучать речь — **ограничение текущего механизма протокола**.

**3. Несколько колонок: общей дедупликации нет**

- Повтор отсеивается только по `message_id` в карте одного `Native`, то есть одного сокета: [native.go:201](/C:/Projects/quasar-bridge/internal/bridge/native.go:201).
- Контекст диалога специально разделён по `device_id`/UUID: [native.go:176](/C:/Projects/quasar-bridge/internal/bridge/native.go:176).
- После получения текста локальный исполнитель запускается без проверки победителя среди колонок: [native.go:612](/C:/Projects/quasar-bridge/internal/bridge/native.go:612). Отмена от колонки останавливает работу лишь когда уже пришла: [native.go:273](/C:/Projects/quasar-bridge/internal/bridge/native.go:273).
- MCP-дедупликация относится только к одинаковым вызовам **внутри одного ответа**: [mcp.go:244](/C:/Projects/quasar-bridge/internal/assistant/mcp.go:244).

**Корень:** независимые мосты не обмениваются информацией об одной услышанной фразе. Отсюда лишние GPT-запросы и потенциально повторные действия HA.

**Вердикт:** **можно исправить в коде** общей координацией мостов. Дедупликация только по тексту и времени будет эвристикой: она может склеить два настоящих запроса. Достоверный признак победителя в текущем коде не используется.

**4. После рестарта ~2,5 минуты: точная причина кодом не установлена**

- Рестарт делает `stop/start`; служебные ожидания ограничены примерно 15 секундами каждый: [control.sh:31](/C:/Projects/quasar-bridge/packaging/speaker/control.sh:31), [control.sh:40](/C:/Projects/quasar-bridge/packaging/speaker/control.sh:40).
- Мост сам не переподключает колонку. Он ждёт её входящий HTTP-запрос, затем устанавливает облачный WebSocket с дедлайном **15 с**, и только потом принимает WebSocket колонки: [proxy.go:52](/C:/Projects/quasar-bridge/internal/bridge/proxy.go:52).
- Shutdown не предусматривает сохранения или передачи активных WebSocket-сессий новому процессу: [main.go:478](/C:/Projects/quasar-bridge/cmd/quasar-bridge/main.go:478), [proxy.go:71](/C:/Projects/quasar-bridge/internal/bridge/proxy.go:71).

**Корень:** рестарт рвёт транспорт, дальнейший график попыток принадлежит клиенту колонки. **Утверждать, что она ждёт именно backoff, heartbeat или конкретный 150-секундный таймер, по этому репозиторию нельзя.** Нужны времена закрытия сокета и следующих подключений.

**Вердикт:** график переподключения — **ограничение прошивки**. В коде можно улучшить закрытие соединений и избегать разрыва; для маршрутизации уже предусмотрен reload без рестарта. Гарантированно сократить именно 2,5 минуты текущих доказательств недостаточно.

**10 наиболее опасных мест**

По приоритету. Это выявленные механизмы риска; подтверждённых запуском `-race` гонок здесь не заявляю.

1. **Fallback без keepalive.** Отказ подавлен, GPT работает, колонка остаётся без поддерживающего потока: [native.go:541](/C:/Projects/quasar-bridge/internal/bridge/native.go:541).
2. **Готовый ответ заблокирован заглушкой.** Исчерпание повторов не освобождает `finishDeferred`; потеря ответа до отмены/90 секунд: [progress.go:228](/C:/Projects/quasar-bridge/internal/bridge/progress.go:228).
3. **Устаревший запрос продолжает выполнять инструменты.** Новый запрос меняет поколение диалога, но не отменяет старый контекст; проверка актуальности стоит после завершения Assistant/Home: [dialogue.go:167](/C:/Projects/quasar-bridge/internal/dialogue/dialogue.go:167), [engine.go:235](/C:/Projects/quasar-bridge/internal/bridge/engine.go:235).
4. **Повторные физические действия между колонками.** Сокетная дедупликация не покрывает другие мосты: [native.go:201](/C:/Projects/quasar-bridge/internal/bridge/native.go:201).
5. **Сетевой I/O под общим `n.mu`.** Медленная запись блокирует обработку отмены, прочих запросов и очистку состояния. Особенно опасна запись с контекстом соединения: [native.go:324](/C:/Projects/quasar-bridge/internal/bridge/native.go:324).
6. **Классификация съедает бюджет до progress.** `Decide` может ждать LLM; отсчёт `ProgressAfter` начинается только потом: [native.go:650](/C:/Projects/quasar-bridge/internal/bridge/native.go:650).
7. **После expiry исчезает защита от позднего аудио.** Через 90 секунд удаляются связи и блокировки; поздние события становятся неизвестными и проходят вниз: [native.go:216](/C:/Projects/quasar-bridge/internal/bridge/native.go:216), [native.go:449](/C:/Projects/quasar-bridge/internal/bridge/native.go:449).
8. **Финальный aggregate ASR не используется как текст.** Он учитывается для логирования, текст берётся из `Recognition`; при пустом массиве возможны потеря запроса или неверный маршрут: [native.go:574](/C:/Projects/quasar-bridge/internal/bridge/native.go:574).
9. **Частичное выполнение плана HA без учёта выполненного остатка.** Действия последовательны; ошибка второго или проверочного чтения возвращает общую ошибку после уже выполненного первого. Повтор пользователем опасен: [controller.go:289](/C:/Projects/quasar-bridge/internal/home/controller.go:289).
10. **Shutdown не управляет активными WebSocket.** Контекст отделён от HTTP-запроса, реестра активных соединений для завершения нет; выход процесса обрывает ответы и оставляет неопределённый результат инструментов: [proxy.go:71](/C:/Projects/quasar-bridge/internal/bridge/proxy.go:71), [main.go:478](/C:/Projects/quasar-bridge/cmd/quasar-bridge/main.go:478).

Итог в проектную память не записывал: твоё прямое требование «только чтение, ничего не менять» распространяется и на заметки.