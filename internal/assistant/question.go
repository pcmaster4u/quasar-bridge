package assistant

import (
	"strings"
	"unicode"
)

func questionWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// ExplicitAction reports whether the phrase contains an action verb, i.e. it
// asks to change something rather than to tell something.
func ExplicitAction(text string) bool {
	for _, w := range questionWords(text) {
		for _, action := range []string{"включить", "выключить", "открыть", "закрыть", "установить", "поставить", "сделать", "запустить", "остановить", "изменить", "удалить", "отправить", "купить", "переключить", "включи", "выключи", "открой", "закрой", "установи", "поставь", "сделай", "запусти", "останови", "измени", "удали", "отправь", "купи", "прибавь", "убавь", "переключи", "погаси", "погасить", "зажги", "зажечь", "подними", "поднять", "опусти", "опустить", "запри", "запереть", "отопри", "добавь", "добавить", "напомни", "напомнить", "нажми", "нажать", "запиши", "записать", "создай", "создать", "отмени", "отменить", "сохрани", "сохранить", "разреши", "запрети", "активируй", "отключи", "подключи", "перезагрузи", "set", "turn", "open", "close", "delete", "send", "lock", "unlock", "play", "start", "stop", "add"} {
			if w == action || w == action+"те" {
				return true
			}
		}
	}
	return false
}

// InformationalQuestion is a conservative budget hint, never an action guard.
// Explicit actions retain the command budget even in a mixed question.
func InformationalQuestion(text string) bool {
	if ExplicitAction(text) {
		return false
	}
	for _, w := range questionWords(text) {
		switch w {
		case "ли", "какая", "какой", "какое", "какие", "какого", "каких", "сколько", "почему", "зачем", "когда", "где", "есть", "состояние", "температура", "влажность", "кто", "кого", "что", "чем", "куда", "откуда", "узнай", "узнать", "скажи", "расскажи", "проверь", "покажи", "what", "which", "how", "is", "are":
			return true
		}
	}
	return strings.Contains(text, "?")
}
