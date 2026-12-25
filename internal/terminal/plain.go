package terminal

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Plain renders terminal output as text: colors and other escape sequences
// are dropped, and a line that was redrawn (a progress bar, an edited
// prompt) reads as it ended up. Moves between lines are ignored, so
// full-screen programs come out garbled.
func Plain(b []byte) string {
	var out strings.Builder
	var line []rune
	col := 0
	for i := 0; i < len(b); {
		c := b[i]
		if c == 0x1b {
			n, final, arg := escape(b[i:])
			i += n
			switch final {
			case 'K':
				switch {
				case arg == 0:
					line = line[:min(col, len(line))]
				case arg == 2:
					line = line[:0]
				}
			case 'C':
				col += min(max(arg, 1), 1000)
			case 'D':
				col = max(0, col-max(arg, 1))
			case 'G':
				col = min(max(arg, 1), 1000) - 1
			}
			continue
		}
		r, n := utf8.DecodeRune(b[i:])
		i += n
		switch {
		case r == '\n':
			out.WriteString(strings.TrimRight(string(line), " "))
			out.WriteByte('\n')
			line, col = line[:0], 0
		case r == '\r':
			col = 0
		case r == '\b':
			col = max(0, col-1)
		case r < ' ' && r != '\t', r == 0x7f, r == utf8.RuneError && n <= 1:
		default:
			for len(line) < col {
				line = append(line, ' ')
			}
			if col < len(line) {
				line[col] = r
			} else {
				line = append(line, r)
			}
			col++
		}
	}
	out.WriteString(strings.TrimRight(string(line), " "))
	return out.String()
}

// escape measures the escape sequence b starts with. For a CSI sequence it
// also returns its final byte and first number.
func escape(b []byte) (n int, final byte, arg int) {
	if len(b) < 2 {
		return len(b), 0, 0
	}
	switch b[1] {
	case '[':
		for i := 2; i < len(b); i++ {
			if b[i] >= 0x40 && b[i] <= 0x7e {
				first, _, _ := strings.Cut(string(b[2:i]), ";")
				arg, _ = strconv.Atoi(first)
				return i + 1, b[i], arg
			}
		}
		return len(b), 0, 0
	case ']', 'P', '_', '^': // up to BEL or ST
		for i := 2; i < len(b); i++ {
			if b[i] == 7 {
				return i + 1, 0, 0
			}
			if b[i] == 0x1b && i+1 < len(b) && b[i+1] == '\\' {
				return i + 2, 0, 0
			}
		}
		return len(b), 0, 0
	case '(', ')', '#', '%':
		return min(3, len(b)), 0, 0
	}
	return 2, 0, 0
}
