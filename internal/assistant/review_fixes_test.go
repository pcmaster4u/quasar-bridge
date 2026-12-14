package assistant

import "testing"

func TestFallbackNoDataIgnoresStateWords(t *testing.T) {
	for _, answer := range []string{"Илай отсутствует дома.", "Движение в коридоре отсутствует.", "Кондиционер сейчас недоступен.", "Нет данных о том, что дверь открывали, она закрыта весь день."} {
		if fallbackNoData(answer) {
			t.Errorf("state answer treated as no data: %q", answer)
		}
	}
	for _, answer := range []string{"Нет данных о том, что дверь открывали, поэтому не могу сказать, кто приходил.", "У меня нет данных о том, что кто-то приходил."} {
		if !fallbackNoData(answer) {
			t.Errorf("no-data answer missed: %q", answer)
		}
	}
}

func TestExplicitAction(t *testing.T) {
	for _, text := range []string{"Включи свет в гараже", "А включи свет в коридоре", "Выключи бойлер", "Открой ворота"} {
		if !ExplicitAction(text) {
			t.Errorf("action missed: %q", text)
		}
	}
	for _, text := range []string{"да", "а вчера", "подробнее", "а в спальне", "Придумай сказку про кота", "Как долго работал кондиционер", "Когда последний раз включали кондиционер в спальне"} {
		if ExplicitAction(text) {
			t.Errorf("not an action: %q", text)
		}
	}
}
