"use strict";

const byId = id => document.getElementById(id);
const pageNames = { overview: "Обзор", account: "ChatGPT", query: "Чат", history: "История", logs: "Журнал событий" };
const state = { page: "overview", status: null, statusBusy: false, historyBusy: false, queryBusy: false, queryDialog: storedQueryDialog(), queryMessages: [], queryExpired: false };
function storedQueryDialog() {
  try { return sessionStorage.getItem("quasarBridge.queryDialog") || ""; } catch (_) { return ""; }
}
function saveQueryDialog(id) {
  state.queryDialog = id;
  try {
    if (id) sessionStorage.setItem("quasarBridge.queryDialog", id);
    else sessionStorage.removeItem("quasarBridge.queryDialog");
  } catch (_) { /* The current tab still keeps its in-memory context. */ }
}
const logState = { cursor: 0, run: "", rows: [], paused: false, busy: false };
const apiNames = { chat_completions: "Chat Completions", responses: "Responses", chatgpt: "ChatGPT" };
const sourceNames = { home_disabled: "Home Assistant отключён", rule: "Совпало правило", default: "Маршрут по умолчанию", classifier: "Классификатор", classifier_error: "Ошибка классификатора; выбран резервный маршрут", mode: "Режим Bridge", pending: "Нужен классификатор", builtin: "Встроенная команда" };
function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}
function message(id, text = "", error = false) {
  const node = byId(id);
  node.textContent = text;
  node.classList.toggle("error", error);
  node.hidden = !text;
}
function routeName(route) {
  return ({ yandex: "Алиса", llm: "Модель", home: "Умный дом", classify: "Классификатор", proxy: "Прокси", observe: "Наблюдение" })[route] || route || "Не определён";
}
function timeText(value) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? String(value || "") : date.toLocaleString("ru-RU");
}
function uptimeText(seconds) {
  if (typeof seconds !== "number") return "—";
  const days = Math.floor(seconds / 86400), hours = Math.floor(seconds % 86400 / 3600), minutes = Math.floor(seconds % 3600 / 60);
  return [days ? days + " д" : "", hours ? hours + " ч" : "", minutes ? minutes + " мин" : "", !days && !hours && !minutes ? Math.floor(seconds) + " с" : ""].filter(Boolean).join(" ");
}
async function request(path, options = {}, timeout = 15000) {
  const controller = new AbortController();
  const timer = window.setTimeout(() => controller.abort(), timeout);
  try {
    const response = await fetch(path, { cache: "no-store", ...options, signal: controller.signal });
    let data;
    try { data = await response.json(); } catch (_) { throw new Error("Bridge вернул некорректный ответ (HTTP " + response.status + ")."); }
    if (!response.ok) {
      const error = new Error(data.error || "Ошибка HTTP " + response.status);
      error.status = response.status;
      throw error;
    }
    return data;
  } catch (error) {
    if (error.name === "AbortError") throw new Error("Bridge не ответил вовремя. Проверьте соединение и попробуйте снова.");
    if (error instanceof TypeError) throw new Error("Нет связи с Bridge. Проверьте адрес панели и SSH-туннель, если он используется.");
    throw error;
  } finally { window.clearTimeout(timer); }
}
const post = (path, data, timeout) => request(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) }, timeout);
function fillFacts(id, entries) {
  byId(id).replaceChildren(...entries.map(([name, value]) => {
    const row = element("div"); row.append(element("dt", "", name), element("dd", "", String(value))); return row;
  }));
}
function setConnected(connected) {
  byId("connection-state").classList.toggle("offline", !connected);
  byId("connection-text").textContent = connected ? "Bridge на связи" : "Нет связи";
}
const stationModels = new Map([
  ["yandexstation", "Яндекс Станция"], ["yandexstation_2", "Яндекс Станция Макс"],
  ["yandexmidi", "Яндекс Станция 2"], ["orion", "Яндекс Станция 3"], ["cucumber", "Яндекс Станция Миди"],
  ["yandexmini", "Яндекс Станция Мини"], ["yandexmini_2", "Яндекс Станция Мини 2"],
  ["bergamot", "Яндекс Станция Мини 3"], ["pickle", "Яндекс Станция Мини 3 Про"],
  ["yandexmicro", "Яндекс Станция Лайт"], ["plum", "Яндекс Станция Лайт 2"],
  ["yandexplum", "Яндекс Станция Лайт 2"], ["mango", "Яндекс Станция Стрит"]
]);
function renderStatus(data) {
  state.status = data;
  setConnected(true);
  if (data.version) byId("version").textContent = "Версия " + data.version;
  byId("overview-mode").textContent = ({ hybrid: "Гибридный режим", observe: "Наблюдение", proxy: "Прокси" })[data.mode] || data.mode || "Работает";
  const speaker = data.speaker || {};
  byId("station-model").textContent = stationModels.get(speaker.model) || speaker.model || "Нет данных";
  byId("station-serial").textContent = speaker.serial_number || "Нет данных";
  byId("station-firmware").textContent = speaker.firmware_version || "Нет данных";
  byId("frames-up").textContent = data.client_frames?.toLocaleString("ru-RU") ?? "—";
  byId("frames-down").textContent = data.server_frames?.toLocaleString("ru-RU") ?? "—";
  byId("channel-uptime").textContent = uptimeText(data.uptime_seconds);
  byId("overview-model").textContent = data.llm_model || "Модель не задана";
  const apiName = apiNames[data.llm_api] || data.llm_api || "Не указан";
  byId("overview-api").textContent = "Подключение · " + apiName;
  byId("account-provider").textContent = data.llm_api === "chatgpt"
    ? "Bridge использует ChatGPT. Выбранная модель — " + (data.llm_model || "не задана") + "."
    : "Текущее подключение — " + apiName + ". Для запросов по подписке выберите провайдер ChatGPT в установщике или конфигурации Bridge.";
  byId("overview-provider-link").hidden = data.llm_api !== "chatgpt";
  fillFacts("overview-state", [["История диалогов", data.conversation_log_enabled ? "Записывается" : "Запись отключена"], ["Home Assistant", data.home_assistant_enabled ? "Включён" : "Отключён"]]);
  const routing = [["Включено правил", data.routing_rules ?? "—"], ["Без совпадения", data.routing_classifier_enabled ? "Выбирает классификатор" : routeName(data.routing_default_route)]];
  if (data.routing_classifier_enabled) routing.push(["При отключении классификатора", routeName(data.routing_default_route)]);
  fillFacts("routing-state", routing);
  const features = [["Инструменты модели", data.assistant_tools_enabled], ["Контекст диалога", data.dialogue_context_enabled], ["MCP-серверы", Number(data.mcp_servers_configured) > 0]];
  byId("feature-state").replaceChildren(...features.map(([name, on]) => element("span", "feature" + (on ? "" : " disabled"), name + (on ? ": включено" : ": отключено"))));
  fillFacts("technical-state", [["Время работы", uptimeText(data.uptime_seconds)], ["Кадров от колонки", data.client_frames ?? "—"], ["Кадров от Яндекса", data.server_frames ?? "—"], ["Ошибок записи истории", data.conversation_log_failures ?? "—"], ["Ревизия маршрутов", data.routing_revision || "—"], ["Панель по сети", data.diagnostics?.network_access ? "Доступна" : "Только localhost"], ["Адрес панели", data.diagnostics?.address || "—"], ["Порт панели", data.diagnostics?.port ?? "—"]]);
  byId("status-json").textContent = JSON.stringify(data, null, 2);
  setQueryBusy(state.queryBusy);
  if (data.capabilities?.query === false) byId("execute-query").title = "Обработчик запросов недоступен";
  else byId("execute-query").removeAttribute("title");
  byId("execute-help").textContent = data.capabilities?.query === false ? "Обработчик запросов недоступен. Проверьте состояние Bridge и повторите подключение." : "Ответы приходят без озвучивания. Воспроизведение имитируется; команды умного дома и изменения настроек выполняются.";
  byId("last-updated").textContent = "Состояние обновлено в " + new Date().toLocaleTimeString("ru-RU");
}
async function loadStatus(reportError = false) {
  if (state.statusBusy) return;
  state.statusBusy = true;
  try {
    renderStatus(await request("api/status"));
    if (reportError) message("global-message");
  } catch (error) { setConnected(false); if (reportError) message("global-message", error.message, true); }
  finally { state.statusBusy = false; }
}
function queryText() {
  const text = byId("query-text").value.trim();
  if (!text) throw new Error("Введите сообщение.");
  if ([...text].length > 8000) throw new Error("Сократите запрос до 8000 символов.");
  return text;
}
function setQueryBusy(busy) {
  state.queryBusy = busy;
  byId("decide-query").disabled = busy || state.status?.capabilities?.decide === false;
  byId("execute-query").disabled = busy || state.queryExpired || !byId("query-text").value.trim() || state.status?.capabilities?.query === false;
  byId("new-query-dialog").disabled = busy;
  byId("chat-context").textContent = busy ? "Ждём ответ…" : state.queryExpired ? "Контекст завершён — начните новый диалог" : state.queryDialog ? "Диалог продолжается" : "Новый диалог";
}
async function decideQuery(event) {
  event.preventDefault();
  if (state.queryBusy) return;
  let text;
  try { text = queryText(); } catch (error) { message("query-message", error.message, true); return; }
  setQueryBusy(true);
  byId("decision-section").hidden = true;
  message("query-message", "Bridge выбирает маршрут. При необходимости вызывается классификатор модели…");
  try {
    const result = await post("api/decide", { text }, 80000);
    byId("decision-route").textContent = routeName(result.route);
    byId("decision-source").textContent = (sourceNames[result.source] || "Источник: " + (result.source || "не определён")) + (result.rule ? ". Правило: " + result.rule : "");
    byId("decision-meta").textContent = typeof result.elapsed_ms === "number" ? (result.elapsed_ms / 1000).toLocaleString("ru-RU", { maximumFractionDigits: 2 }) + " с" : "";
    byId("decision-json").textContent = JSON.stringify(result, null, 2);
    byId("decision-section").hidden = false;
    message("query-message", "Маршрут выбран по действующим настройкам. Команда не выполнялась.");
  } catch (error) { message("query-message", error.message, true); }
  finally { setQueryBusy(false); }
}
function renderQueryPlayback(result) {
  const playback = result.playback || [];
  const report = element("details", "chat-playback");
  report.append(element("summary", "", "Подготовленные команды плееру"), element("p", "muted small", result.playback_simulated ? "Воспроизведение имитируется. Команды не отправлены плееру колонки." : "Доставка команд на колонку не подтверждена."));
  const sounds = { notification: "Сигнал уведомления", success: "Сигнал успеха", error: "Сигнал ошибки", timer: "Сигнал таймера" };
  const commands = { pause: "Пауза", stop: "Остановка воспроизведения" };
  report.append(...playback.map((request, index) => {
    const entry = element("div", "history-item");
    entry.append(element("h4", "history-query", (index + 1) + ". " + (request.title || sounds[request.sound] || commands[request.command] || "Музыка")));
    const tracks = request.tracks?.length ? request.tracks : request.url ? [{ url: request.url, title: request.title }] : [];
    if (tracks.length) {
      const sources = element("ol", "setting-values");
      for (const track of tracks) {
        const source = element("li");
        if (track.title) source.append(element("strong", "", track.title), element("br"));
        source.append(element("code", "", track.url));
        sources.append(source);
      }
      entry.append(element("p", "muted small", "Исходные аудиоссылки в порядке воспроизведения:"), sources);
    }
    return entry;
  }));
  return report;
}
function saveChat() {
  try {
    const messages = state.queryMessages.slice(-80);
    while (JSON.stringify(messages).length > 300000) messages.shift();
    sessionStorage.setItem("quasarBridge.chat", JSON.stringify({ dialog_id: state.queryDialog, messages, draft: byId("query-text").value, expired: state.queryExpired }));
  } catch (_) { /* Storage can be unavailable; the open chat remains usable. */ }
}
function sizeQueryInput() {
  const input = byId("query-text");
  input.style.height = "auto";
  input.style.height = Math.min(input.scrollHeight, 180) + "px";
  const length = [...input.value].length;
  byId("chat-count").textContent = length.toLocaleString("ru-RU") + " / 8 000";
  byId("chat-count").hidden = length < 7000;
  setQueryBusy(state.queryBusy);
}
async function copyChatText(text, button) {
  try {
    if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(text);
    else {
      const input = element("textarea", "visually-hidden", text);
      document.body.append(input); input.select();
      try { if (!document.execCommand("copy")) throw new Error("copy failed"); }
      finally { input.remove(); button.focus(); }
    }
    button.textContent = "Скопировано";
  } catch (_) { button.textContent = "Выделите текст для копирования"; }
}
function messageBubble(role, author, text, timestamp) {
  const entry = element("article", "chat-message from-" + role);
  const meta = element("div", "chat-message-meta");
  meta.append(element("strong", "", author));
  if (timestamp) {
    const time = element("time", "", new Date(timestamp).toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" }));
    time.dateTime = timestamp;
    time.title = timeText(timestamp);
    meta.append(time);
  }
  const bubble = element("div", "chat-bubble");
  bubble.append(element("p", "chat-text", text));
  entry.append(meta, bubble);
  return entry;
}
function chatMessageNode(record) {
  const author = record.role === "user" ? "Вы" : record.route === "yandex" ? "Алиса" : record.route === "llm" ? "Нейросеть" : "Bridge";
  const entry = messageBubble(record.role, author, record.text, record.time);
  if (record.status) entry.classList.add("is-" + record.status);
  if (Array.isArray(record.playback) && record.playback.length) entry.querySelector(".chat-bubble").append(renderQueryPlayback(record));
  if (record.role === "assistant" && !record.status) {
    const tools = element("div", "chat-message-tools");
    const timing = typeof record.elapsed_ms === "number" ? (record.elapsed_ms / 1000).toLocaleString("ru-RU", { maximumFractionDigits: 2 }) + " с" : "";
    tools.append(element("span", "", [routeName(record.route), timing].filter(Boolean).join(" · ")));
    const copy = element("button", "quiet", "Скопировать"); copy.type = "button";
    copy.addEventListener("click", () => copyChatText(record.text, copy)); tools.append(copy); entry.append(tools);
  }
  if (record.status === "error" && record.retry) {
    const retry = element("button", "quiet chat-retry", "Вернуть сообщение в поле ввода"); retry.type = "button";
    retry.addEventListener("click", () => { byId("query-text").value = record.retry; sizeQueryInput(); saveChat(); byId("query-text").focus(); }); entry.append(retry);
  }
  return entry;
}
function appendChatMessage(record) {
  state.queryMessages.push(record);
  const node = chatMessageNode(record);
  byId("chat-messages").append(node);
  if (state.queryMessages.length > 80) { state.queryMessages.shift(); byId("chat-messages").firstElementChild.remove(); }
  byId("chat-empty").hidden = true;
  byId("chat-scroll").scrollTop = byId("chat-scroll").scrollHeight;
  saveChat();
  return node;
}
function restoreChat() {
  try {
    const raw = sessionStorage.getItem("quasarBridge.chat");
    const saved = raw && raw.length < 400000 ? JSON.parse(raw) : null;
    if (saved?.dialog_id === state.queryDialog && Array.isArray(saved.messages)) {
      state.queryExpired = saved.expired === true;
      state.queryMessages = saved.messages.slice(-80).filter(record => record && ["user", "assistant"].includes(record.role) && typeof record.text === "string");
      for (const record of state.queryMessages) {
        if (record.status === "pending") { record.status = "error"; record.text = "Страница была закрыта до получения ответа. Результат запроса неизвестен; проверьте его перед повторной отправкой."; }
        byId("chat-messages").append(chatMessageNode(record));
      }
      byId("query-text").value = typeof saved.draft === "string" ? saved.draft.slice(0, 8000) : "";
    }
  } catch (_) { /* Ignore unavailable storage or an invalid saved transcript. */ }
  byId("chat-empty").hidden = !!state.queryMessages.length;
  sizeQueryInput();
}
async function executeQuery(event) {
  event?.preventDefault();
  if (state.queryBusy || state.queryExpired) return;
  let text;
  try { text = queryText(); } catch (error) { message("chat-feedback", error.message, true); return; }
  message("chat-feedback");
  appendChatMessage({ role: "user", text, time: new Date().toISOString() });
  byId("query-text").value = "";
  setQueryBusy(true);
  sizeQueryInput();
  const reply = { role: "assistant", text: "Ждём ответ…", status: "pending", retry: text };
  const pending = appendChatMessage(reply);
  byId("query-text").focus({ preventScroll: true });
  try {
    const payload = { text };
    if (state.queryDialog) payload.dialog_id = state.queryDialog;
    const result = await post("api/query", payload, 180000);
    saveQueryDialog(result.dialog_id || "");
    Object.assign(reply, { text: result.answer || "Запрос завершён без текстового ответа.", status: "", retry: "", route: result.route, elapsed_ms: result.elapsed_ms, time: new Date().toISOString(), playback: result.playback, playback_simulated: result.playback_simulated });
    loadStatus();
  } catch (error) {
    state.queryExpired = error.message.includes("unknown or expired dialog_id");
    reply.status = "error";
    const errors = {
      "Diagnostic query failed; inspect the operational log": "Не удалось получить ответ. Подробности доступны в журнале событий. Перед повторной отправкой команды проверьте, выполнилась ли она.",
      "Another diagnostic query or route check is running": "Уже выполняется другой запрос или проверка маршрута. Дождитесь завершения и попробуйте снова.",
      "Text query control is unavailable": "Обработчик сообщений недоступен. Проверьте состояние Bridge.",
      "too many active query dialogs; retry after an idle dialog expires": "Достигнут лимит активных диалогов. Подождите, пока завершится один из неиспользуемых диалогов, и попробуйте снова."
    };
    reply.text = state.queryExpired ? "Контекст диалога истёк или Bridge был перезапущен. Нажмите «Новый диалог», чтобы продолжить." : errors[error.message] || error.message;
  } finally {
    const scroll = byId("chat-scroll"), nearBottom = scroll.scrollHeight - scroll.scrollTop - scroll.clientHeight < 120;
    pending.replaceWith(chatMessageNode(reply));
    setQueryBusy(false); saveChat();
    if (nearBottom) scroll.scrollTop = scroll.scrollHeight;
  }
}
function renderHistory(items) {
  const list = byId("history-items");
  if (!items.length) {
    list.replaceChildren(element("p", "empty-state", "Записей не найдено. Измените текст поиска или период."));
    return;
  }
  const days = document.createDocumentFragment();
  const dateLabel = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "long", year: "numeric" });
  let day, previousDate;
  // SearchHistory returns the most recent matches first. Read each exchange from top to bottom.
  for (const item of items.slice().reverse()) {
    const date = dateLabel.format(new Date(item.time));
    if (date !== previousDate) {
      day = element("section", "history-day");
      day.append(element("h4", "history-date", date));
      days.append(day);
      previousDate = date;
    }
    const turn = element("div", "history-turn");
    turn.append(messageBubble("user", "Пользователь", item.query, item.time));
    const author = item.route === "llm" ? "Нейросеть" : item.route ? routeName(item.route) : "Колонка";
    if (item.answer) turn.append(messageBubble("assistant", author, item.answer));
    const status = { interrupted: "Запрос прерван", incomplete: "Запись неполная", no_answer: "Текст ответа не записан" }[item.status];
    if (status || !item.answer) {
      const note = status || "Текст ответа не записан";
      turn.append(element("p", "history-note", !item.answer && item.route ? author + " · " + note : note));
    }
    day.append(turn);
  }
  list.replaceChildren(days);
  list.scrollTop = list.scrollHeight;
}
async function loadHistory(event) {
  if (event) event.preventDefault();
  if (state.historyBusy) return;
  const since = byId("history-since").value;
  const until = byId("history-until").value;
  if (since && until && since > until) { message("history-message", "Начало периода должно быть раньше окончания.", true); return; }
  const params = new URLSearchParams({ query: byId("history-search").value.trim(), limit: byId("history-limit").value });
  if (since) params.set("since", new Date(since + "T00:00:00").toISOString());
  if (until) { const end = new Date(until + "T00:00:00"); end.setDate(end.getDate() + 1); params.set("until", end.toISOString()); }
  state.historyBusy = true; byId("search-history").disabled = true; message("history-message", "Ищем записи…");
  try {
    const result = await request("api/history?" + params);
    const items = result.items || [];
    const filtered = params.get("query") || since || until || params.get("limit") !== "20";
    byId("history-filter-toggle").textContent = filtered ? "Изменить фильтры" : "Поиск и фильтры";
    const noun = { one: "запрос", few: "запроса", many: "запросов" }[new Intl.PluralRules("ru-RU").select(items.length)];
    byId("history-summary").textContent = items.length + " " + noun + " · " + Intl.DateTimeFormat().resolvedOptions().timeZone;
    renderHistory(items);
    message("history-message", [result.partial && "Показана часть истории.", !result.recording && "Запись новых диалогов отключена в настройках."].filter(Boolean).join(" "));
  } catch (error) { message("history-message", error.message, true); if (!byId("history-items").querySelector("article")) byId("history-items").replaceChildren(element("p", "empty-state", "История недоступна. Повторите поиск после восстановления связи.")); }
  finally { state.historyBusy = false; byId("search-history").disabled = false; }
}
function packetRow(text, id, run) {
  const row = element("details", "log-packet");
  const body = element("pre", "packet-body");
  row.append(element("summary", "", text), body);
  if (id === 0) {
    body.textContent = "Пакет больше 1 МиБ. Доступна только краткая запись.";
    return row;
  }
  let loading = false;
  row.addEventListener("toggle", async () => {
    if (!row.open) { body.textContent = ""; return; }
    if (loading) return;
    loading = true;
    body.textContent = "Загружаем пакет…";
    try {
      const packet = await request("logs/" + id + "?" + new URLSearchParams({ run }), {}, 5000);
      if (row.open) body.textContent = JSON.stringify(packet, null, 2);
    } catch (error) {
      if (row.open) body.textContent = error.message;
    } finally { loading = false; }
  });
  return row;
}

const frameDirections = new Map([["client", "↑ От колонки"], ["server", "↓ От Яндекса"]]);

function logRow(line, run) {
  let text = line, level = "", direction, id;
  try {
    const { time, level: severity, msg, packet_id, ...fields } = JSON.parse(line);
    if (msg === "frame" && frameDirections.has(fields.direction)) {
      direction = fields.direction;
      delete fields.direction;
    }
    const values = Object.entries(fields).map(([key, value]) => key + "=" + JSON.stringify(value));
    text = [time ? new Date(time).toLocaleTimeString("ru-RU") : "", severity, msg, ...values].filter(v => v !== undefined).join(" ");
    level = String(severity || "").toUpperCase();
    if (msg === "frame" && Number.isSafeInteger(packet_id) && packet_id >= 0) id = packet_id;
  } catch (_) { /* Plain text log records are still searchable. */ }
  const node = id === undefined ? element("div", "log-line", text) : packetRow(text, id, run);
  if (direction) {
    const label = frameDirections.get(direction);
    node.dataset.direction = direction;
    const heading = id === undefined ? node : node.querySelector("summary");
    heading.prepend(element("span", "log-direction", label), " ");
    text += ` ${label} direction="${direction}"`;
  }
  return { node, level, search: text.toLocaleLowerCase("ru-RU") };
}

function filterLogs() {
  const query = byId("log-search").value.trim().toLocaleLowerCase("ru-RU");
  const level = byId("log-level").value;
  let visible = false;
  for (const row of logState.rows) {
    row.node.hidden = Boolean((level && row.level !== level) || (query && !row.search.includes(query)));
    if (!row.node.hidden) visible = true;
  }
  const empty = byId("log-empty");
  empty.hidden = visible;
  empty.textContent = logState.rows.length ? "По выбранным фильтрам событий нет." : "Событий пока нет. Повторите действие на колонке.";
}

const logEncoder = new TextEncoder();
function appendLogs(data) {
  const log = byId("log");
  const atEnd = log.scrollHeight - log.scrollTop - log.clientHeight < 48 && !log.querySelector("details[open]:not([hidden])");
  const reset = data.reset || logState.run !== data.run;
  if (reset) {
    log.replaceChildren(byId("log-empty"));
    logState.rows = [];
  }
  logState.run = data.run;
  logState.cursor = data.cursor;
  if (!reset && !data.text) return;
  const fragment = document.createDocumentFragment();
  const raw = data.text || "";
  let start = data.cursor - logEncoder.encode(raw).length;
  for (const line of raw.split("\n")) {
    if (!line) { start++; continue; }
    const row = logRow(line, data.run);
    row.start = start;
    start += logEncoder.encode(line).length + 1;
    logState.rows.push(row);
    fragment.append(row.node);
  }
  let expired = 0;
  while (expired < logState.rows.length && logState.rows[expired].start < data.cursor - 1048576) {
    logState.rows[expired++].node.remove();
  }
  if (expired) logState.rows.splice(0, expired);
  log.append(fragment);
  filterLogs();
  if (atEnd) log.scrollTop = log.scrollHeight;
}

async function loadLogs() {
  if (logState.paused || logState.busy || document.hidden || state.page !== "logs") return;
  logState.busy = true;
  try {
    const data = await request("logs?" + new URLSearchParams({ after: String(logState.cursor), run: logState.run }), {}, 5000);
    if (logState.paused) return;
    appendLogs(data);
    if (data.version) byId("version").textContent = "Версия " + data.version;
    byId("limit").textContent = data.truncated ? "Начало журнала уже вышло за лимит 1 МиБ. Скачайте файл сейчас; полный сервисный журнал остаётся на колонке." : "Доступны события с запуска Bridge, до 1 МиБ. Файл содержит журнал, версию и текущее состояние Bridge.";
    byId("connection").classList.remove("error");
    byId("connection").textContent = "Обновлено в " + new Date().toLocaleTimeString("ru-RU") + ". Новые события появляются автоматически.";
  } catch (error) { if (!logState.paused) { byId("connection").classList.add("error"); byId("connection").textContent = error.message + " Панель попробует снова."; } }
  finally { logState.busy = false; }
}
function navigate() {
  const requested = location.hash.slice(1);
  const page = Object.hasOwn(pageNames, requested) ? requested : "overview";
  state.page = page;
  for (const id of Object.keys(pageNames)) byId(id).hidden = id !== page;
  document.querySelectorAll(".nav-link").forEach(link => { const active = link.hash === "#" + page; link.classList.toggle("active", active); if (active) link.setAttribute("aria-current", "page"); else link.removeAttribute("aria-current"); });
  byId("page-title").textContent = pageNames[page]; document.title = pageNames[page] + " — Quasar Bridge";
  if (page === "account") loadAccount();
  if (page === "history") loadHistory();
  if (page === "logs") loadLogs();
  if (page === "query") {
    sizeQueryInput();
    byId("chat-scroll").scrollTop = byId("chat-scroll").scrollHeight;
  }
  window.scrollTo(0, 0);
}
document.querySelector(".skip-link").addEventListener("click", event => { event.preventDefault(); byId("content").focus(); });
byId("refresh-status").addEventListener("click", () => loadStatus(true));
byId("query-form").addEventListener("submit", executeQuery);
byId("decide-query").addEventListener("click", decideQuery);
byId("query-text").addEventListener("input", () => { sizeQueryInput(); saveChat(); byId("decision-section").hidden = true; message("query-message"); message("chat-feedback"); });
byId("query-text").addEventListener("keydown", event => {
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing && event.keyCode !== 229) { event.preventDefault(); byId("query-form").requestSubmit(); }
});
document.querySelectorAll("[data-chat-prompt]").forEach(button => button.addEventListener("click", () => { byId("query-text").value = button.dataset.chatPrompt; sizeQueryInput(); saveChat(); byId("query-text").focus(); }));
byId("new-query-dialog").addEventListener("click", () => {
  if (state.queryBusy) return;
  saveQueryDialog("");
  state.queryMessages = []; state.queryExpired = false;
  byId("chat-messages").replaceChildren(); byId("chat-empty").hidden = false;
  byId("decision-section").hidden = true;
  message("query-message"); message("chat-feedback");
  setQueryBusy(false); saveChat();
  byId("query-text").focus();
});
byId("history-form").addEventListener("submit", loadHistory);
byId("history-filter-toggle").addEventListener("click", event => {
  const toggle = event.currentTarget;
  toggle.setAttribute("aria-expanded", String(toggle.getAttribute("aria-expanded") !== "true"));
});
byId("pause").addEventListener("click", () => { logState.paused = !logState.paused; byId("pause").textContent = logState.paused ? "Продолжить обновление" : "Приостановить обновление"; byId("pause").setAttribute("aria-pressed", String(logState.paused)); if (logState.paused) byId("connection").textContent = "Обновление страницы приостановлено. Bridge продолжает записывать события."; else loadLogs(); });
byId("log-search").addEventListener("input", filterLogs);
byId("log-level").addEventListener("change", filterLogs);
window.addEventListener("hashchange", navigate);
document.addEventListener("visibilitychange", () => { if (!document.hidden) { loadStatus(); loadLogs(); } });
setupAccount();
restoreChat();
loadStatus();
navigate();
window.setInterval(() => { if (!document.hidden) loadStatus(); }, 5000);
window.setInterval(loadLogs, 1500);
