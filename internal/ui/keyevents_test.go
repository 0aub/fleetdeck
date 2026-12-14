package ui

import "testing"

func TestKeyEvents(t *testing.T) {
	in := make(chan byte, 64)
	for _, b := range []byte("\x1b[Aa\r\x7f\x1b[6~") {
		in <- b
	}
	for _, b := range []byte("س") {
		in <- b
	}
	in <- 0x1b // a lone Esc
	close(in)
	var got []Key
	for k := range KeyEvents(in) {
		got = append(got, k)
	}
	want := []Key{{Name: "up"}, {Rune: 'a'}, {Name: "enter"}, {Name: "backspace"}, {Name: "pgdown"}, {Rune: 'س'}, {Name: "esc"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("key %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}
