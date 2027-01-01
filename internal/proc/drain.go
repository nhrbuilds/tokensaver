package proc

import (
	"io"
	"os"
	"time"
)

const (
	// drainIdle is how long a pipe may stay silent after the command exited.
	drainIdle = time.Second
	// drainTotal bounds how long a background process that keeps writing is
	// read after the command exited.
	drainTotal = 5 * time.Second
	// drainBytes bounds what is read after the exit: the largest pipe an
	// unprivileged process can set, which the command may have left unread,
	// plus 10 MiB from a background process.
	drainBytes = 11 << 20
)

// CutNotice is what a result says when Drain stopped before the pipe closed.
const CutNotice = "tokensaver: a background process still held the output; later output was not captured\n"

// Drain copies r, the read end of a child's output pipe, into w. It reads to
// EOF while the child runs. Once exited is closed, a grandchild that holds the
// pipe is read for as long as it keeps producing, within the bounds above;
// time blocked in w does not count against them. Drain closes r and reports
// whether it stopped before EOF.
func Drain(r *os.File, exited <-chan struct{}, w io.Writer) (cut bool) {
	// Reads happen aside, so that the bounds also hold on platforms whose
	// pipes take no deadline. The unbuffered channel makes two buffers enough.
	chunks := make(chan []byte)
	stop := make(chan struct{})
	defer r.Close()
	defer close(stop)
	go func() {
		defer close(chunks)
		var bufs [2][64 << 10]byte
		for i := 0; ; i ^= 1 {
			n, err := r.Read(bufs[i][:])
			if n > 0 {
				select {
				case chunks <- bufs[i][:n]:
				case <-stop:
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					select {
					case chunks <- nil: // a broken pipe is not a complete one
					case <-stop:
					}
				}
				return
			}
		}
	}()

	var end time.Time // zero while the child runs
	read := 0
	for {
		var expired <-chan time.Time
		var timer *time.Timer
		if !end.IsZero() {
			left := time.Until(end)
			if left <= 0 || read >= drainBytes {
				return true
			}
			timer = time.NewTimer(min(left, drainIdle))
			expired = timer.C
		}
		select {
		case <-exited:
			exited = nil
			end = time.Now().Add(drainTotal)
		case <-expired:
			return true
		case chunk, ok := <-chunks:
			if !ok {
				return false
			}
			if chunk == nil {
				return true
			}
			start := time.Now()
			w.Write(chunk)
			if !end.IsZero() {
				read += len(chunk)
				end = end.Add(time.Since(start))
			}
		}
		if timer != nil {
			timer.Stop()
		}
	}
}
