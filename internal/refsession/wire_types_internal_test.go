package refsession

import "testing"

// Two versions of Stem talk to each other, so a message keeps its number for good. Two
// branches that both take the next free number meet here.
func TestEachMessageHasItsOwnNumber(t *testing.T) {
	t.Parallel()
	numbers := []struct {
		name   string
		kind   messageType
		number byte
	}{
		{"hello", msgHello, 1},
		{"welcome", msgWelcome, 2},
		{"refused", msgRefused, 3},
		{"alive", msgAlive, 4},
		{"token", msgToken, 5},
		{"goodbye", msgGoodbye, 6},
		{"check", msgCheck, 7},
		{"checked", msgChecked, 8},
		{"trial", msgTrial, 9},
		{"listening", msgListening, 10},
		{"counted", msgCounted, 11},
	}
	owner := map[messageType]string{}
	for _, m := range numbers {
		if byte(m.kind) != m.number {
			t.Errorf("%s has number %d, want %d", m.name, m.kind, m.number)
		}
		if other, taken := owner[m.kind]; taken {
			t.Errorf("%s and %s share number %d", other, m.name, m.kind)
		}
		owner[m.kind] = m.name
	}
	for number := range 256 {
		if kind := messageType(number); kind.valid() && owner[kind] == "" {
			t.Errorf("message %d is accepted and not in this list", number)
		}
	}
}

// A later version may say more about its reflector in the same answer.
func TestAnAnswerMayGrow(t *testing.T) {
	t.Parallel()
	var got State
	err := decodeBody([]byte(`{"running":true,"linkMbps":2500,"maxMbps":1000,"later":{"port":3842}}`), &got)
	if want := (State{Running: true, LinkMbps: 2500, MaxMbps: 1000}); err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}
