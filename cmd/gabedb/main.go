// Command gabedb creates, opens and serves a gabe-owners-db database.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/engine"
	"github.com/stray4x/gabe-owners-db/internal/repl"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
)

const usage = `Usage: gabedb <command> [arguments]

Commands:
  init <dir>   create a new database in <dir>
  repl <dir>   open the database in <dir> in an interactive shell
  serve <dir>  run the server for the database in <dir>
  help         show this message
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run executes args and returns the exit code: 0 ok, 1 command failed, 2 bad usage.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "init":
		if len(args) != 2 {
			fmt.Fprintf(stderr, "gabedb init: expected one argument, the data directory\n\n%s", usage)
			return 2
		}
		if err := initDB(args[1]); err != nil {
			fmt.Fprintf(stderr, "gabedb init: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Created a new database in %s\n", args[1])
		return 0
	case "repl":
		if len(args) != 2 {
			fmt.Fprintf(stderr, "gabedb repl: expected one argument, the data directory\n\n%s", usage)
			return 2
		}
		if err := replDB(args[1], stdin, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "gabedb repl: %v\n", err)
			return 1
		}
		return 0
	case "serve":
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

// initDB creates dir if needed and a database in it; like initdb, it refuses a directory that is not empty.
func initDB(dir string) error {
	entries, err := os.ReadDir(dir)
	switch {
	case err == nil && len(entries) > 0:
		return fmt.Errorf("directory %s exists and is not empty", dir)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// MkdirAll keeps the mode of a directory that already existed, so close it to the owner explicitly.
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	return catalog.Init(vfs.NewOS(dir))
}

// replDB opens the database in dir and runs the shell on it; prompts appear only when stdin is a terminal.
func replDB(dir string, stdin io.Reader, stdout, stderr io.Writer) error {
	db, err := engine.Open(vfs.NewOS(dir))
	if err != nil {
		return err
	}
	return errors.Join(repl.Run(db, stdin, stdout, stderr, isTerminal(stdin)), db.Close())
}

// isTerminal reports whether r is a character device, such as the terminal the user types in.
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
