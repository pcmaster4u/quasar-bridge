package bridge

import (
	"cmp"
	"strings"
	"unicode"
	"unicode/utf8"

	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
)

const refusalWindowRunes = 320

type refusalWindow struct {
	text     string
	closed   bool
	unsafe   bool
	extended bool
}

// leadActionRefusal reports a first sentence that refuses some other action,
// e.g. «Выключить свет в гостиной я сейчас не могу.»: Alice mixes the previous
// command into the answer, and the refusal of the actual question follows.
func leadActionRefusal(text string) bool {
	s := stripRefusalLead(strings.Join(strings.Fields(strings.ToLower(text)), " "))
	if !strings.Contains(s, "не могу") || strings.HasPrefix(s, "не ") || strings.HasPrefix(s, "я не ") {
		return false
	}
	// A sentence that is a refusal by itself must not wait for a second one:
	// the speech may start first and the interception would be lost.
	for _, lead := range []string{"извините", "простите", "к сожалению"} {
		if strings.HasPrefix(s, lead) {
			return false
		}
	}
	for _, marker := range defaultRefusalConfig().ContainsAny {
		if strings.Contains(s, marker) {
			return false
		}
	}
	return true
}

// append accepts both speech deltas and cumulative text snapshots.
func (w *refusalWindow) append(text string) string {
	if w.closed {
		return ""
	}
	if strings.HasPrefix(text, w.text) {
		text = strings.TrimPrefix(text, w.text)
	}
	count := len([]rune(w.text))
	for _, r := range text {
		if count == refusalWindowRunes {
			w.closed = true
			break
		}
		w.text += string(r)
		count++
		if strings.ContainsRune(".!?…\n", r) {
			if !w.extended && leadActionRefusal(w.text) {
				w.extended = true
				continue
			}
			w.closed = true
			break
		}
	}
	if count == refusalWindowRunes {
		w.closed = true
	}
	return w.text
}

func (n *Native) refusalCandidateLocked(p *nativeRequest, e *server.TServerMessage_TEvent) (string, bool) {
	if !p.cloud || p.ttsStarted || p.refusal.unsafe {
		return "", false
	}
	text := ""
	final := false
	if r := e.GetAliceResponse(); r != nil {
		if !canReplaceResponse(r) {
			p.refusal.unsafe = true
			return "", false
		}
		final = !r.GetResponse().GetIsStreaming()
		var cards []string
		for _, card := range r.GetResponse().GetCards() {
			cards = append(cards, card.GetText())
		}
		text = strings.Join(cards, " ")
		if strings.TrimSpace(text) == "" {
			text = r.GetVoiceResponse().GetOutputSpeech().GetText()
		}
	} else if d := e.GetDeferredAliceResponse(); d != nil {
		final = d.GetIsLast()
		base := d.GetBaseResponse()
		if !onlyPlaceholders(base.GetDirectives()) {
			p.refusal.unsafe = true
			return "", false
		}
		text = cmp.Or(base.GetText(), deferredResponseSpeech(base))
	} else {
		return "", false
	}
	text = p.refusal.append(text)
	if final && strings.TrimSpace(text) != "" {
		p.refusal.closed = true
	}
	return text, p.refusal.closed && strings.TrimSpace(text) != ""
}

func defaultRefusalConfig() RefusalConfig {
	markers := []string{"не знаю", "не в курсе", "не нашла подходящих устройств", "не нашел подходящих устройств", "не нашёл подходящих устройств", "понятия не имею", "затрудняюсь", "нет данных", "нет доступа", "не могу ответить", "не могу помочь", "не могу обсуждать", "не могу выполнить", "не могу понять", "не буду отвечать", "не поняла", "не понял", "не понимаю", "не удалось понять", "не умею", "не отвечу", "нет информации", "я не вижу показания", "я не вижу показаний", "я не вижу данных", "не вижу данных", "не вижу, кто", "не вижу, когда", "не вижу, где", "не вижу, сколько", "мне не видно", "мне это не видно", "мне не известно", "мне неизвестно"}
	prefixes := []string{"не могу", "я не могу", "я не буду", "не буду", "не поняла", "я не поняла", "не понял", "я не понял", "извините", "простите", "к сожалению", "не знаю", "я не знаю", "я пока не умею", "пока не умею", "увы", "не в курсе", "я не в курсе", "я не нашла подходящих устройств", "я не нашел подходящих устройств", "я не нашёл подходящих устройств", "не нашла подходящих устройств", "не нашел подходящих устройств", "не нашёл подходящих устройств", "понятия не имею", "я понятия не имею", "затрудняюсь", "я затрудняюсь", "нет данных", "нет доступа", "у меня нет данных", "у меня нет доступа", "этого я не знаю", "этого не знаю", "у меня нет информации", "я не вижу", "не вижу", "мне не известно", "мне неизвестно"}
	return RefusalConfig{Enabled: true, Prefixes: prefixes, ContainsAny: markers}
}

func refusalTermIn(text, term string) bool {
	for start := 0; start <= len(text); {
		i := strings.Index(text[start:], term)
		if i < 0 {
			return false
		}
		i += start
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(term):])
		word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
		if (i == 0 || !word(before)) && (i+len(term) == len(text) || !word(after)) {
			return true
		}
		start = i + len(term)
	}
	return false
}

// cutSentence splits at the first sentence end (.!?… followed by a space), the
// same ends that close refusalWindow; «21.5» has no space and stays whole.
func cutSentence(s string) (string, string, bool) {
	rs := []rune(s)
	for i := 0; i+1 < len(rs); i++ {
		if strings.ContainsRune(".!?…", rs[i]) && rs[i+1] == ' ' {
			return string(rs[:i+1]), string(rs[i+2:]), true
		}
	}
	return s, "", false
}

func (p *RoutingPolicy) refusalAnswer(text, question string) bool {
	if !p.refusalEnabled {
		return false
	}
	s := stripRefusalLead(strings.Join(strings.Fields(strings.ToLower(text)), " "))
	for _, failure := range []string{"устройство недоступно", "устройства недоступны", "не умеет", "не поддерживает"} {
		if strings.Contains(s, failure) {
			return false
		}
	}
	question = strings.Join(strings.Fields(strings.ToLower(question)), " ")
	for _, prefix := range p.refusalPrefixes {
		if strings.HasPrefix(s, prefix) {
			for _, phrase := range p.refusalPhrases {
				if refusalTermIn(s, phrase) && !refusalTermIn(question, phrase) {
					return true
				}
			}
		}
	}
	// «Выключить свет я сейчас не могу. А кто дома, я не знаю.»: the first
	// sentence belongs to the previous command, the refusal comes after it.
	if first, rest, ok := cutSentence(s); ok && leadActionRefusal(first) {
		for _, phrase := range p.refusalPhrases {
			if refusalTermIn(rest, phrase) && !refusalTermIn(question, phrase) {
				return true
			}
		}
	}
	return false
}

func (e *Engine) IsRefusalAnswer(text, question string) bool {
	return e.policy().refusalAnswer(text, question)
}

func (n *Native) isRefusalAnswer(text, question string) bool {
	if detector, ok := n.resolver.(interface{ IsRefusalAnswer(string, string) bool }); ok {
		return detector.IsRefusalAnswer(text, question)
	}
	if _, ok := n.resolver.(interface{ IsRefusal(string) bool }); ok {
		return n.isRefusal(text) && !n.isRefusal(question)
	}
	return builtInRouting.refusalAnswer(text, question)
}
