package upstream

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
)

type Frame struct {
	Raw   []byte
	Data  []byte
	Event string
}

// ReadFrame preserves wire bytes and parses CRLF, comments and multiline data, across arbitrary network chunks.
func ReadFrame(r *bufio.Reader, limit int) (Frame, error) {
	var f Frame
	var data []string
	for {
		line, prefix, e := r.ReadLine()
		if e != nil {
			if len(f.Raw) > 0 {
				return f, io.ErrUnexpectedEOF
			}
			return f, e
		}
		if len(f.Raw)+len(line)+1 > limit {
			return f, errors.New("sse_event_too_large")
		}
		f.Raw = append(f.Raw, line...)
		f.Raw = append(f.Raw, '\n')
		if prefix {
			return f, errors.New("sse_event_too_large")
		}
		if len(line) == 0 {
			f.Data = []byte(strings.Join(data, "\n"))
			return f, nil
		}
		if line[0] == ':' {
			continue
		}
		name, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(name) {
		case "data":
			data = append(data, string(value))
		case "event":
			f.Event = string(value)
		}
	}
}
