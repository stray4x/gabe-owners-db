// Package acceptance checks milestone criteria end to end, with the real gabedb binary in separate processes.
package acceptance

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gabedb builds the binary once per test into a temporary directory.
func gabedb(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gabedb")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/gabedb").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

// session runs one gabedb process with script as its input and returns what it printed.
func session(t *testing.T, bin string, script string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Stdin = strings.NewReader(script)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil || stderr.Len() != 0 {
		t.Fatalf("gabedb %s: %v\nstderr: %s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String()
}

// TestM1 is M1's "Done when": table, rows, new column, WHERE, restart; the data is there and old rows show the default.
func TestM1(t *testing.T) {
	bin := gabedb(t)
	dir := filepath.Join(t.TempDir(), "data")
	session(t, bin, "", "init", dir)

	first := session(t, bin, `
create table users (id int not null, name text);
insert into users values (1, 'Ann'), (2, 'Bob');
alter table users add column age int default 18;
insert into users values (3, 'Cy', 40);
select name, age from users where age > 20;
`, "repl", dir)
	wantFirst := "CREATE TABLE\nINSERT 0 2\nALTER TABLE\nINSERT 0 1\n" +
		" name | age\n" +
		"------+-----\n" +
		" Cy   |  40\n" +
		"(1 row)\n\n"
	if first != wantFirst {
		t.Errorf("first process printed:\n%s\nwant:\n%s", first, wantFirst)
	}

	second := session(t, bin, `
select * from users where id < 3;
select name from users where age = 18 or name like 'C%';
`, "repl", dir)
	wantSecond := "" +
		" id | name | age\n" +
		"----+------+-----\n" +
		"  1 | Ann  |  18\n" +
		"  2 | Bob  |  18\n" +
		"(2 rows)\n\n" +
		" name\n" +
		"------\n" +
		" Ann\n" +
		" Bob\n" +
		" Cy\n" +
		"(3 rows)\n\n"
	if second != wantSecond {
		t.Errorf("second process printed:\n%s\nwant:\n%s", second, wantSecond)
	}
}
