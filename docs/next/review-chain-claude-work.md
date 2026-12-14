# Проверка цепочки «Алиса → Gemini → Claude» (ветка bridge-next)

Проверял рабочий Claude на Mac, 14.12.2026, по коммиту 7cd8885. Код не менял.

Тесты: временные тесты на три живых отказа написал, но запустить `go test` в этой сессии не дали права (команда требует подтверждения, а сессия без диалога). Файлы удалил. Поэтому всё ниже основано на чтении кода и на уже существующих зелёных тестах, на которые даю ссылки. Код тестов для проверки приведён в конце, его можно запустить на lab.

Пометки: «видел в коде» — прочитано в файле; «вывод» — следует из кода, но не проверено на колонке.

## 1. Почему три отказа не ушли модели

### «Кто последний пришел домой» и «Когда последний раз включали кондиционер…»

Две причины, и каждая сама по себе отсекает отказ.

**Причина А: directive `draw_scled_animations` (видел в коде).**
Первый кадр облака — `AliceResponse` с directives `draw_scled_animations` + `tts_play_placeholder`.
- `internal/bridge/refusal.go:53-56`: для `AliceResponse` вызывается `canReplaceResponse(r)`.
- `internal/bridge/native.go:828-841`: `onlyPlaceholders` разрешает только `client_action:tts_play_placeholder`, любой другой directive даёт `false`.
- Значит, `p.refusal.unsafe = true` (`refusal.go:55`), а `refusal.go:48` дальше возвращает `false` для всех кадров этого запроса. Оба `DeferredAliceResponse` с текстом отказа уже не проверяются.

**Причина Б: ответ начинается с «Этого» (видел в коде).**
Даже без анимации текст «Этого я не знаю: …» не проходит `refusalAnswer`:
- `refusal.go:113-127`: отказ засчитывается, только если нормализованный текст **начинается** с одного из `prefixes`. «этого я не знаю» не начинается ни с «не знаю», ни с «я не знаю».
- `routing.go:326`: `stripRefusalLead` срезает только «да», «правда», «если честно», «честно», «что ж» и т. п. «Этого» и «Хм» в списке нет.
- Во втором ответе («Этого я не знаю: у меня нет данных…») то же самое: «у меня нет данных» стоит в середине, а не в начале.

### «Какая температура на улице»

Кадр подходящий: только `tts_play_placeholder`, текст в карточке, `AliceResponse` пришёл до `TtsSpeak`. Окно отказа берёт «Не нашла подходящих устройств.» (закрывается на первой точке, `refusal.go:36`). Но:

**Причина: конфиг колонки заменил встроенные списки отказов (видел в коде и в тесте).**
- `cmd/quasar-bridge/config.go:85-86`: значения по умолчанию кладутся в структуру, потом поверх читается JSON. Массив из JSON заменяет массив по умолчанию целиком, а не дополняет его. Это подтверждает существующий тест `cmd/quasar-bridge/config_test.go:172-173`: `"rules":[]` даёт 0 правил.
- Значит, на колонке действуют только перечисленные в `routing.refusal` `prefixes` и `contains_any`. Там нет «не нашла подходящих устройств», «нет данных», «нет доступа», «не в курсе», «затрудняюсь», которые есть во встроенном `defaultRefusalConfig` (`refusal.go:86-87`).
- «не нашла подходящих устройств.» не начинается ни с одного префикса колонки, поэтому `refusalAnswer` = false, и ответ уходит на колонку как есть.

Со встроенными списками этот ответ был бы признан отказом и ушёл бы в `Fallback` (вывод по `refusal.go:120-125`: префикс и фраза совпадают, в вопросе фразы нет).

## 2. Находки, самые важные сверху

### 1. [важно] Любой directive, кроме placeholder, навсегда выключает перехват отказа
- Где: `internal/bridge/refusal.go:53-56`, `:70-72`; `internal/bridge/native.go:834-841`.
- Что: `draw_scled_animations` (анимация на экране/светодиодах) считается «действием», запрос помечается `unsafe`. По живому журналу так выглядят как минимум два из трёх отказов, то есть основной вид отказа нейросетевой Алисы не перехватывается никогда.
- Пример: «Кто последний пришел домой» → «Этого я не знаю…».
- Как чинить: завести короткий белый список безвредных directives (`tts_play_placeholder`, `draw_scled_animations`; другие добавлять только после того, как увидели их в журнале). В `onlyPlaceholders` пропускать их. В `captureCloud` (`retry_capture.go:44`, `:56-59`) поведение для истории тоже станет другим, это надо учесть.
- Риск: низкий, если список узкий. Анимация к этому моменту уже ушла на колонку; после подмены ответа она будет показана вместе с ответом модели, это косметика. Широкий список (например «всё, что client_action») опасен: под client_action бывают и настоящие действия на колонке.

### 2. [важно] Отказ распознаётся только по началу фразы; «Этого я не знаю» не проходит
- Где: `internal/bridge/refusal.go:113-127`, `internal/bridge/routing.go:326`.
- Что: требуется, чтобы ответ начинался с префикса. Отказы нейросетевой Алисы начинаются с «Этого я не знаю», «Хм, не знаю», «Боюсь, …».
- Пример: оба отказа из журнала, «Этого я не знаю: у меня нет данных о том, когда включали кондиционер в спальне.»
- Как чинить: самый безопасный шаг — добавить в `prefixes` (и в конфиг колонки, и в `defaultRefusalConfig`) «этого я не знаю», «этого не знаю», «у меня нет данных», «я не вижу»; в `refusalLeads` — «хм», «боюсь». Шире: считать отказом, если фраза из `contains_any` стоит в первых 3–4 словах первого предложения.
- Риск: средний для широкого варианта (ложные отказы вида «Этого я не знаю, но обычно…» уйдут модели, это лишние секунды, но не вред). Узкий вариант со списком — низкий.

### 3. [важно] Конфиг колонки перекрывает встроенные списки отказов
- Где: `cmd/quasar-bridge/config.go:85-86` (поведение JSON), `internal/bridge/refusal.go:86-87` (что потеряно); подтверждение: `cmd/quasar-bridge/config_test.go:172-173`.
- Что: «не нашла подходящих устройств», «нет данных», «нет доступа», «не в курсе», «понятия не имею», «затрудняюсь» на колонке не работают.
- Пример: «Какая температура на улице» → «Не нашла подходящих устройств. Проверьте настройки умного дома.»
- Как чинить: проще всего — убрать блок `routing.refusal` из конфига колонки (оставить `"enabled": true`, а списки взять встроенные) или переписать его полным встроенным списком плюс находка 2. В коде можно сделать объединение: пользовательские списки добавляются к встроенным, а не заменяют их.
- Риск: низкий для конфига. Но см. находку 5: после этого исправления «не нашла подходящих устройств» начнёт ловить и **команды**.

### 4. [важно] Тайм-аут основной модели наступает через 60–65 с, а запросу дано 90 с
- Где: `internal/assistant/agent.go:60` (65 с на попытку), `internal/llm/client.go:214` (60 с на HTTP-запрос), `internal/bridge/native.go:186` (90 с на весь запрос), `internal/assistant/fallback.go:18`, `:33-42`.
- Что: условие «основная модель не ответила вовремя → запасная» на деле срабатывает только через ~60 с. Цель 5–10 с так не достигается. После этого у Claude остаётся ≤30 с; если его не хватит, контекст запроса истекает, а `native.go:665-667` и `:536-538` просто выходят без ответа: колонка замолкает, пользователь не слышит даже «не получилось».
- Пример: Gemini подвис на «Узнай какая температура на улице» → тишина ~60 с, потом ответ Claude или ничего.
- Как чинить: отдельный срок для основной модели на вопросах (например 8–10 с) в `complete()`: `context.WithTimeout` вокруг `completeOnce` первой модели, при `DeadlineExceeded` — запасная со своим сроком (например 15 с). При истечении общего контекста отдавать короткий ответ об ошибке, если колонка ещё слушает.
- Риск: средний. Короткий срок обрывает Gemini, который мог бы ответить на 11-й секунде, и деньги уходят на два вызова. Обрывать можно только вопросы (`InformationalQuestion`), команды — нет: иначе вызов, изменивший дом, может завершиться уже после обрыва (вывод).

### 5. [важно] После отказа Алисы команда уходит модели с полным набором инструментов
- Где: `internal/bridge/native.go:518-553` (перехват отказа без проверки, вопрос это или команда), `internal/bridge/engine.go:123-153`, `internal/assistant/agent.go:65-86` (для не-вопроса берутся все инструменты).
- Что: перехват отказа не различает вопрос и команду. «Включи свет в гараже» → Алиса «Не нашла подходящих устройств» → (после исправления находки 3) Gemini выполняет команду через ha-mcp. Это противоречит пункту 4 замысла («команды выполняет Алиса»). Двойного выполнения в этом примере нет, раз Алиса ничего не сделала.
  Двойное выполнение возможно, если Алиса выполнила часть составной команды и отказалась по остальному («Включи свет и телевизор» → свет включила, про телевизор «не могу»). Действия умного дома Яндекс выполняет в облаке, на колонку directive об этом не приходит, поэтому `onlyPlaceholders` не доказывает, что ничего не было выполнено (вывод, на колонке не проверял). Сейчас такие ответы обычно не начинаются с префикса отказа, так что риск низкий, но после расширения правил (находка 2) он вырастет.
- Как чинить: решение за владельцем. Вариант по замыслу — в `native.go:520` добавить условие `assistant.InformationalQuestion(p.text)` (или аналог в пакете bridge), то есть передавать модели только вопросы. Если команды после отказа модели всё же нужны, то хотя бы не передавать их, когда ответ Алисы содержит что-то кроме отказа.
- Риск: низкий; потеряется только «спасение» команд, которые Алиса не нашла.

### 6. [средне] Продолжение диалога 5 минут обходит Алису, включая команды
- Где: `internal/bridge/engine.go:239-241`, `internal/dialogue/dialogue.go:267`.
- Что: после ответа модели любая фраза, начинающаяся с «а », «и », «ещё », в течение `ttl_seconds` 300 уходит модели (источник `dialogue`), если её раньше не забрало правило. Алиса её не видит. Командой займётся Gemini с полным набором инструментов.
- Пример: после «Узнай кто последний пришел домой» сказать «А включи свет в коридоре» или «А есть горячая вода» (Алиса на второй знает ответ за <1 с, а модель потратит 5+ с).
- Как чинить: для `dialogue` учитывать вид фразы: если `InformationalQuestion` = false (команда), отправлять в `yandex`. Для вопросов можно оставить как есть.
- Риск: низкий; «А выключи его» (с местоимением из прошлого ответа) Алиса не поймёт, но и так это команда, а не вопрос.

### 7. [средне] Подмена потокового ответа после того, как облачный AliceResponse уже ушёл на колонку, не проверена ни тестом, ни вживую
- Где: `internal/bridge/native.go:599` (кадр без решения сразу уходит на колонку), `internal/bridge/progress.go:113-122` (мост шлёт свой `AliceResponse` с новым `ResponseId`), тест `internal/bridge/native_deferred_refusal_test.go:44-95`.
- Что: в живой форме отказа сначала приходит `AliceResponse` (streaming, placeholder, без текста). Он пустой, окно не закрыто, поэтому кадр отдаётся колонке. Отказ приходит позже в `DeferredAliceResponse`, и мост поверх шлёт второй `AliceResponse` того же запроса. Существующий тест `TestNativeStreamedRefusalUsesLLM` присылает только `DeferredAliceResponse`, без первого `AliceResponse`, то есть живую последовательность не повторяет. Как колонка поведёт себя со вторым `AliceResponse` — неизвестно. Сейчас этот путь вживую ни разу не срабатывал (из-за находки 1).
- Как чинить: после исправления 1 и 2 сделать тест с точной последовательностью из журнала (AliceResponse с анимацией → пустой Deferred → Deferred с отказом, `IsLast`) и проверить голосом на колонке.
- Риск: самого теста нет. Если колонка второй `AliceResponse` не примет, вариант — придерживать пустой первый `AliceResponse` до решения по окну (это добавит задержку к обычным ответам Алисы, нужно ограничить по времени).

### 8. [средне] Нет данных об уличной температуре в снимке дома; на этом ушло 18,6 с
- Где: конфиг `home_snapshot.entities`; `internal/assistant/agent.go:91-93` (снимок идёт в system).
- Что: в снимке нет датчика улицы, поэтому Gemini три раза искал (10,4 с), сказал «нет данных», а Claude нашёл (8,2 с).
- Как чинить: добавить в `entities` уличный датчик (и другие частые вопросы). Это даст ответ за один раунд без инструментов.
- Риск: низкий; растёт размер system (лимит `max_chars` 4000).

### 9. [мелко] Окно отказа — только первое предложение
- Где: `internal/bridge/refusal.go:36`.
- Что: если Алиса начинает с короткой фразы («Хм.», «Секунду.»), окно закрывается на ней и отказ во втором предложении не виден.
- Как чинить: игнорировать первое предложение короче 2–3 слов.
- Риск: низкий.

### 10. [мелко] Признак «данных нет» у основной модели — подстроки, без учёта отрицаний
- Где: `internal/assistant/fallback.go:84-93`.
- Что: «не нашел»/«нет данных» в нормальном ответе («Нет данных о том, что дверь открывали, она закрыта весь день») вызывают лишний запрос к Claude (+5–8 с). А «Датчик недоступен», «Информация отсутствует», «Не могу определить» запасную модель не вызывают.
- Как чинить: проверять только начало ответа или первое предложение; добавить «недоступ», «отсутству», «не могу определить».
- Риск: низкий.

### 11. [мелко] Текст ошибки говорит о «локальной модели»
- Где: `internal/bridge/native.go:545`, `:678`.
- Что: после ошибки обеих облачных моделей колонка говорит «Сейчас не получилось получить ответ локальной модели.» Вводит в заблуждение.
- Как чинить: «Сейчас не получилось получить ответ.»
- Риск: нет; проверить тесты, которые сравнивают эту строку.

### 12. [мелко] Классификатор в конфиге колонки не работает
- Где: `internal/bridge/routing.go:84-89`, `internal/bridge/engine.go:242-244`.
- Что: `default_route: "yandex"` без `classifier.enabled: true` выключает классификатор; его `prompt`, `timeout_ms`, `on_error` ни на что не влияют. Для замысла это правильно (всё нераспознанное идёт к Алисе), но длинный промпт в конфиге вводит в заблуждение.
- Как чинить: убрать промпт из конфига колонки или пометить, что он выключен.
- Риск: нет.

## 3. Что работает по замыслу (видел в коде)
- Запасная модель не вызывается для команд и после изменяющих инструментов: `fallback.go:22-35`, `fallback_guard.go`.
- После подмены облачная озвучка отказа блокируется: `native.go:508-516` (`p.local` → `blocked`), отмена облачного запроса — `progress.go:63-64`.
- Отказ после начала речи Алисы не подменяется: `refusal.go:48` (`p.ttsStarted`). Двойной речи нет, но и «спасения» нет — по замыслу так и должно быть.
- Вопрос, который сам содержит фразу отказа («ты не знаешь…»), не считается отказом: `refusal.go:123`.
- Правила `ask_home`/`spotify`/`complex_queries` отправляют фразу сразу модели, Алиса её не получает и ничего не выполняет: `native.go:711-722` (`sendCancel`).

## 4. Какие вопросы не попадают к Алисе
1. Начинающиеся с «узнай», «спроси дом(а)» (правило `ask_home`).
2. Со словом «спотифай» в любой форме, включая команды («выключи спотифай»).
3. «спроси нейросеть / модель…», а также «используй нейросеть» (повтор, `retry.go:19`).
4. Фразы на «а », «и », «ещё », «почему », «повтори » в течение 5 минут после ответа модели (находка 6).

## 5. Порядок исправлений
1. Находки 3 и 2 (конфиг и префиксы) — без кода или почти без кода.
2. Находка 5 (только вопросы после отказа) — до того, как перехват начнёт ловить команды.
3. Находка 1 (белый список directives) + тест из находки 7 + голосовая проверка на колонке.
4. Находка 4 (срок основной модели).

## Приложение: временный тест для проверки разбора (не в git)
Положить в `internal/bridge/zz_review_test.go`, запустить `go test ./internal/bridge/ -run Review -v`, потом удалить. Ожидаемый результат по разбору выше: `case1-as-log=false` в обоих вариантах (анимация), `case1-no-scled=false` в обоих («Этого…»), `no-scled «Я не знаю»=true` в обоих (контрольный случай: без анимации и с правильным началом перехват работает), `case3=false` со списками колонки и `true` со встроенными.

```go
package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	common "github.com/skrashevich/quasar-go-genproto/proto/alice/megamind/protos/common"
	directives "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/directives"
	request "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_request"
	response "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_response"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	client "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/client"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	deferred "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/streaming"
)

func reviewPolicy(t *testing.T, r RefusalConfig) *RoutingPolicy {
	cfg := DefaultRoutingConfig()
	cfg.Rules, cfg.DefaultRoute, cfg.Refusal = nil, "yandex", r
	p, err := CompileRouting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type reviewResolver struct {
	p      *RoutingPolicy
	called chan string
}

func (r reviewResolver) Resolve(context.Context, string) (Resolution, error) { return Resolution{Route: "yandex"}, nil }
func (r reviewResolver) Fallback(_ context.Context, q string) (Resolution, error) {
	r.called <- q
	return Resolution{Route: "llm", Answer: "ok"}, nil
}
func (r reviewResolver) IsRefusalAnswer(a, q string) bool { return r.p.refusalAnswer(a, q) }

func reviewRun(t *testing.T, p *RoutingPolicy, id, q string, frames ...[]byte) bool {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	up, down := make(chan []byte, 16), make(chan []byte, 64)
	res := reviewResolver{p: p, called: make(chan string, 1)}
	n := NewNative(ctx, func(_ context.Context, _ websocket.MessageType, b []byte) error { up <- b; return nil }, func(_ context.Context, _ websocket.MessageType, b []byte) error { down <- b; return nil }, res)
	defer n.Close()
	n.ProgressWatchdogAfter = 5 * time.Millisecond
	in := aa(&client.TClientMessage{Message: &client.TClientMessage_Event{Event: &client.TClientMessage_TEvent{Header: &header.TEventHeader{MessageId: id}, Event: &client.TClientMessage_TEvent_TextInput{TextInput: &request.TAliceRequestProto{Request: &request.TAliceRequestProto_TRequest{Event: &common.TEvent{Text: new(q)}}}}}}})
	_ = n.Client(ctx, websocket.MessageBinary, in)
	<-up
	for _, f := range frames {
		_ = n.Server(ctx, websocket.MessageBinary, f)
	}
	select {
	case <-res.called:
		return true
	case <-time.After(200 * time.Millisecond):
		return false
	}
}

func reviewAlice(id string, ds []string, card string, streaming bool) []byte {
	var dir []*directives.TDirective
	for _, d := range ds {
		dir = append(dir, &directives.TDirective{Type: "client_action", Name: d})
	}
	r := &response.TAliceResponseProto{Response: &response.TAliceResponseProto_TResponse{IsStreaming: streaming, Directives: dir}, VoiceResponse: &response.TAliceResponseProto_TVoiceResponse{OutputSpeech: &response.TAliceResponseProto_TVoiceResponse_TOutputSpeech{Text: new(card)}}}
	if card != "" {
		r.Response.Cards = []*response.TAliceResponseProto_TResponse_TCard{{Type: "simple_text", Text: new(card)}}
	}
	return aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: id}, Event: &server.TServerMessage_TEvent_AliceResponse{AliceResponse: r}}}})
}

func reviewDeferred(id, text string, last bool) []byte {
	base := &deferred.TDeferedAliceResponseProto_TBaseResponse{}
	if text != "" {
		base.Text = &text
	}
	return aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: id}, Event: &server.TServerMessage_TEvent_DeferredAliceResponse{DeferredAliceResponse: &deferred.TDeferedAliceResponseProto{IsLast: last, TDeferredResponse: &deferred.TDeferedAliceResponseProto_BaseResponse{BaseResponse: base}}}}}})
}

func TestReviewChain(t *testing.T) {
	column := RefusalConfig{Enabled: true,
		Prefixes:    []string{"не могу", "я не могу", "я не буду", "не буду", "не поняла", "я не поняла", "не понял", "я не понял", "извините", "простите", "к сожалению", "не знаю", "я не знаю", "я пока не умею", "пока не умею", "увы"},
		ContainsAny: []string{"не могу помочь", "не могу обсуждать", "не могу выполнить", "не могу понять", "не могу ответить", "не буду отвечать", "не поняла", "не понял", "не понимаю", "не удалось понять", "не знаю", "не умею", "не отвечу"}}
	ref := "Этого я не знаю: я не вижу, кто и когда приходит домой."
	card := "Не нашла подходящих устройств. Проверьте настройки умного дома."
	for name, p := range map[string]*RoutingPolicy{"column": reviewPolicy(t, column), "default": reviewPolicy(t, defaultRefusalConfig())} {
		a := reviewRun(t, p, "a"+name, "кто последний пришел домой", reviewAlice("a"+name, []string{"draw_scled_animations", "tts_play_placeholder"}, "", true), reviewDeferred("a"+name, "", false), reviewDeferred("a"+name, ref, true))
		b := reviewRun(t, p, "b"+name, "кто последний пришел домой", reviewAlice("b"+name, []string{"tts_play_placeholder"}, "", true), reviewDeferred("b"+name, "", false), reviewDeferred("b"+name, ref, true))
		c := reviewRun(t, p, "c"+name, "кто последний пришел домой", reviewAlice("c"+name, []string{"tts_play_placeholder"}, "", true), reviewDeferred("c"+name, "", false), reviewDeferred("c"+name, "Я не знаю, кто приходит домой.", true))
		d := reviewRun(t, p, "d"+name, "какая температура на улице", reviewAlice("d"+name, []string{"tts_play_placeholder"}, card, false))
		t.Logf("%s: case1-as-log=%v case1-no-scled=%v no-scled «Я не знаю»=%v case3=%v", name, a, b, c, d)
	}
}
```
