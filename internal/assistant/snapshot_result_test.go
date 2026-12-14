package assistant

import "testing"

func TestSnapshotResultAcceptsStringAndArray(t *testing.T) {
	want := `[["person.sivan","Sivan","","home",""]]`
	for name, raw := range map[string]string{
		"string": `{"success":true,"result":"[[\"person.sivan\",\"Sivan\",\"\",\"home\",\"\"]]"}`,
		"array":  `{"success":true,"result":[["person.sivan","Sivan","","home",""]],"listeners":{}}`,
	} {
		got, ok := snapshotResult([]byte(raw))
		if !ok || got != want {
			t.Fatalf("%s: got %q ok=%v", name, got, ok)
		}
	}
	for _, raw := range []string{`{"success":false,"result":[]}`, `{"success":true,"result":""}`, `{"success":true}`, `{"success":true,"result":{"a":1}}`, `not json`} {
		if _, ok := snapshotResult([]byte(raw)); ok {
			t.Fatalf("accepted %q", raw)
		}
	}
}
