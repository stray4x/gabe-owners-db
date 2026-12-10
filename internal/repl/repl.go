// Package repl is the interactive shell: it reads SQL, runs it on the engine and prints results like psql.
package repl

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/stray4x/gabe-owners-db/internal/engine"
)

// Executor runs SQL; *engine.Engine implements it.
type Executor interface {
	Exec(sql string) ([]*engine.Result, error)
}

// Prompts, as psql shows them: one for a new statement, one while a statement continues on the next line.
const (
	promptNew      = "gabedb=> "
	promptContinue = "gabedb-> "
)

// maxLine is the longest input line accepted, so a long INSERT fits.
const maxLine = 1 << 20

// Run reads lines from in until \q or end of input; prompts are printed only when interactive is true.
func Run(db Executor, in io.Reader, out, errOut io.Writer, interactive bool) error {
	if interactive {
		fmt.Fprintln(out, `gabedb shell. End statements with ";", type \q to quit.`)
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), maxLine)
	var split splitter
	for {
		if interactive {
			if split.empty() {
				fmt.Fprint(out, promptNew)
			} else {
				fmt.Fprint(out, promptContinue)
			}
		}
		if !scanner.Scan() {
			break
		}
		line := scanner.Text()
		// As in psql, a backslash command works even in the middle of a statement.
		if strings.HasPrefix(strings.TrimSpace(line), `\`) {
			if quit := metaCommand(strings.TrimSpace(line), errOut); quit {
				return nil
			}
			continue
		}
		for _, stmt := range split.add(line + "\n") {
			execute(db, stmt, out, errOut)
		}
	}
	if interactive {
		fmt.Fprintln(out)
	}
	if !split.empty() {
		execute(db, split.rest(), out, errOut)
	}
	return scanner.Err()
}

// metaCommand handles a backslash command and reports whether the shell should quit.
func metaCommand(cmd string, errOut io.Writer) bool {
	if cmd == `\q` {
		return true
	}
	fmt.Fprintf(errOut, "invalid command %s\n", strings.Fields(cmd)[0])
	return false
}

// execute runs one statement and prints its results, or its error with the place it points to.
func execute(db Executor, stmt string, out, errOut io.Writer) {
	stmt = strings.TrimLeft(stmt, " \t\r\n")
	results, err := db.Exec(stmt)
	for _, res := range results {
		printResult(out, res)
	}
	if err != nil {
		printError(errOut, strings.TrimRight(stmt, " \t\r\n"), err)
	}
}
