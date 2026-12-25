package terminal

import (
	_ "embed"
	"strconv"
	"strings"
)

//go:embed shell.sh
var shellScript string

// Shell is the command that runs a terminal's shell inside a sandbox, with
// the output marks Terminal reads. It needs only bash and util-linux's
// script, which Debian-based images have.
func Shell(id string) []string {
	return []string{"sh", "-c", launch, "sh", strings.NewReplacer("@ID@", id, "@COLS@", strconv.Itoa(Cols), "@ROWS@", strconv.Itoa(Rows)).Replace(shellScript)}
}

// script(1) allocates the pseudo-terminal.
const launch = `for c in script bash; do
  command -v $c >/dev/null || { echo "Terminals need $c, which this sandbox's image doesn't have."; exit 127; }
done
exec script -qfc "$1" /dev/null`

// Resize is the command that changes a terminal's size from beside it; the
// kernel tells the program in the foreground.
func Resize(id string, cols, rows int) []string {
	return []string{"sh", "-c", `stty -F "$(cat "/tmp/.beethoven-term-$0")" cols "$1" rows "$2"`, id, strconv.Itoa(cols), strconv.Itoa(rows)}
}
