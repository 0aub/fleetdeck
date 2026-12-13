package ui

import "os"

// Keys puts the terminal in a mode where single key presses arrive without
// Enter or echo, and sends them on the returned channel. Ctrl+C still ends
// the program. restore puts the terminal back; ok is false where this isn't
// supported, and then no keys arrive.
func Keys(f *os.File) (keys <-chan byte, restore func(), ok bool) {
	ch := make(chan byte, 8)
	restore, ok = rawMode(f)
	if !ok {
		return ch, func() {}, false
	}
	go func() {
		buf := make([]byte, 1)
		for {
			n, err := f.Read(buf)
			if err != nil {
				close(ch)
				return
			}
			if n == 1 {
				ch <- buf[0]
			}
		}
	}()
	return ch, restore, true
}
