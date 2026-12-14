package assistant

import (
	"strings"
	"unicode"
)

// InformationalQuestion is a conservative budget hint, never an action guard.
// Explicit actions retain the command budget even in a mixed question.
func InformationalQuestion(text string) bool {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	for _, w := range words {
		for _, action := range []string{"включить", "выключить", "открыть", "закрыть", "установить", "поставить", "сделать", "запустить", "остановить", "изменить", "удалить", "отправить", "купить", "переключить", "включи", "выключи", "открой", "закрой", "установи", "поставь", "сделай", "запусти", "останови", "измени", "удали", "отправь", "купи", "прибавь", "убавь", "переключи", "set", "turn", "open", "close", "delete", "send"} {
			if w == action || w == action+"те" {
				return false
			}
		}
	}
	for _, w := range words {
		switch w {
		case "ли", "какая", "какой", "какое", "какие", "какого", "каких", "сколько", "почему", "зачем", "когда", "где", "есть", "состояние", "температура", "влажность", "кто", "кого", "что", "чем", "куда", "откуда", "узнай", "узнать", "скажи", "расскажи", "проверь", "покажи", "what", "which", "how", "is", "are":
			return true
		}
	}
	return strings.Contains(text, "?")
}
