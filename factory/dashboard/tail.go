package dashboard

import (
	"bytes"
	"os"
)

// tailBlock is how much of a file one read from its end takes.
const tailBlock = 64 << 10

// lastLine is the last line of the file at path, without its newline, that
// parse accepts, as parse reads it. It reads the file from its end, a block at
// a time, only until it finds that line. It is false if the file is missing,
// cannot be read or has no line that parse accepts. The Dashboard reads with
// it the end of driver.log and of the transcript of an Attempt.
func lastLine[T any](path string, parse func([]byte) (T, bool)) (T, bool) {
	var zero T
	f, err := os.Open(path) //nolint:gosec // a file of the .factory/ the Dashboard shows
	if err != nil {
		return zero, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return zero, false
	}
	// rest is the end of the file not parsed yet: a line whose start is in a
	// block not read yet.
	var rest []byte
	for end := info.Size(); end > 0; {
		start := max(end-tailBlock, 0)
		buf := make([]byte, end-start, int(end-start)+len(rest))
		if _, err := f.ReadAt(buf, start); err != nil {
			return zero, false
		}
		buf = append(buf, rest...)
		for {
			i := bytes.LastIndexByte(buf, '\n')
			if i < 0 {
				break
			}
			if l, ok := parse(buf[i+1:]); ok {
				return l, true
			}
			buf = buf[:i]
		}
		rest, end = buf, start
	}
	return parse(rest)
}
