// Command gabedb creates, opens and serves a gabe-owners-db database.
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `Usage: gabedb <command> [arguments]

Commands:
  init <dir>   create a new database in <dir>
  repl <dir>   open the database in <dir> in an interactive shell
  serve <dir>  run the server for the database in <dir>
  help         show this message
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes args and returns the exit code: 0 ok, 1 command failed, 2 bad usage.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "init", "repl", "serve":
		fmt.Fprintf(stderr, "gabedb %s: not implemented yet\n", args[0])
		return 1
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "gabedb: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
