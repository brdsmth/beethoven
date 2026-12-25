package fake

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/brdsmth/beethoven/internal/sandbox"
)

// shell stands in for a terminal's shell, printing the same marks. It
// knows "echo", "exit", "false" and "serve", which runs until ctrl-c.
func shell(ctx context.Context, c sandbox.Cmd) (int, error) {
	type key struct {
		b   byte
		err error
	}
	keys := make(chan key)
	go func() {
		in := bufio.NewReader(c.Stdin)
		for {
			b, err := in.ReadByte()
			select {
			case keys <- key{b, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	next := func() (byte, error) {
		select {
		case k := <-keys:
			return k.b, k.err
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	line, exit := "", 0
	prompt := func() { fmt.Fprintf(c.Stdout, "\x1b]133;D;%d\a/workspace $ \x1b]133;B\a", exit) }
	prompt()
	for {
		b, err := next()
		if err == io.EOF {
			return 0, nil
		}
		if err != nil {
			return -1, err
		}
		if b == 0x15 {
			line = ""
			continue
		}
		if b != '\r' {
			line += string(rune(b))
			continue
		}
		line = strings.NewReplacer("\x1b[200~", "", "\x1b[201~", "", "\x05", "").Replace(line)
		fmt.Fprintf(c.Stdout, "%s\r\n\x1b]133;C\a", line)
		cmd, arg, _ := strings.Cut(line, " ")
		exit = 0
		switch cmd {
		case "echo":
			fmt.Fprintf(c.Stdout, "%s\r\n", arg)
		case "false":
			exit = 1
		case "exit":
			return 0, nil
		case "serve":
			fmt.Fprint(c.Stdout, "listening\r\n")
			for b, err = next(); b != 3; b, err = next() {
				if err != nil {
					return -1, err
				}
			}
			fmt.Fprint(c.Stdout, "^C\r\n")
			exit = 130
		}
		line = ""
		prompt()
	}
}
