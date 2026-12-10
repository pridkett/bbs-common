package terminal

import (
	"errors"
	"io"
)

// RestoreDisplay returns a door or full-screen editor to the caller's main
// buffer. It also handles programs killed before their deferred cleanup ran.
const RestoreDisplay = "\x1b[?1006l\x1b[?1003l\x1b[?1002l\x1b[?1000l\x1b[?2004l\x1b[?1049l\x1b[?7h" + Reset + "\x1b[?25h"

// CopyOutput belongs to the terminal client. Only the consumer can restore its
// display after EOF or a broken connection; the server cannot deliver cleanup
// through a failed socket. Raw-mode restoration remains the local client's job.
func CopyOutput(out io.Writer, in io.Reader) (err error) {
	defer func() {
		n, e := io.WriteString(out, RestoreDisplay)
		if e == nil && n != len(RestoreDisplay) {
			e = io.ErrShortWrite
		}
		err = errors.Join(err, e)
	}()
	_, err = io.Copy(out, in)
	return err
}
