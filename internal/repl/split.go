package repl

// splitter collects input and cuts it into statements at semicolons that are outside quotes and comments.
type splitter struct {
	buf      []byte
	scanned  int  // how much of buf has been scanned
	start    int  // where the current statement starts in buf
	inSingle bool // inside '...'
	inDouble bool // inside "..."
	inLine   bool // inside -- comment
}

// add appends text and returns every statement it completes, each including its semicolon.
func (s *splitter) add(text string) []string {
	s.buf = append(s.buf, text...)
	var stmts []string
	for ; s.scanned < len(s.buf); s.scanned++ {
		c := s.buf[s.scanned]
		switch {
		case s.inLine:
			s.inLine = c != '\n'
		case s.inSingle:
			s.inSingle = c != '\''
		case s.inDouble:
			s.inDouble = c != '"'
		case c == '\'':
			s.inSingle = true
		case c == '"':
			s.inDouble = true
		case c == '-' && s.scanned+1 < len(s.buf) && s.buf[s.scanned+1] == '-':
			s.inLine = true
		case c == ';':
			stmts = append(stmts, string(s.buf[s.start:s.scanned+1]))
			s.start = s.scanned + 1
		}
	}
	s.buf = s.buf[s.start:]
	s.scanned -= s.start
	s.start = 0
	return stmts
}

// rest returns the text after the last complete statement.
func (s *splitter) rest() string {
	return string(s.buf)
}

// empty reports whether nothing but whitespace and -- comments is waiting for a semicolon.
func (s *splitter) empty() bool {
	for i := 0; i < len(s.buf); i++ {
		switch c := s.buf[i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
		case c == '-' && i+1 < len(s.buf) && s.buf[i+1] == '-':
			for i < len(s.buf) && s.buf[i] != '\n' {
				i++
			}
		default:
			return false
		}
	}
	return true
}

// SplitStatements cuts a script into statements the way the shell does, at semicolons outside quotes and comments.
func SplitStatements(script string) []string {
	var s splitter
	stmts := s.add(script + "\n")
	if !s.empty() {
		stmts = append(stmts, s.rest())
	}
	return stmts
}
