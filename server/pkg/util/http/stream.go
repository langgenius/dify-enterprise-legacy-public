package http

import (
	"bufio"
	"io"
	"net/http"
	"strings"
)

type SSEStream struct {
	reader  io.ReadCloser
	scanner *bufio.Scanner
}

// Event represents a parsed Server-Sent Event
type Event struct {
	Data  string
	Event string
	ID    string
	Retry string
}

func (s *SSEStream) ReadEvent() (*Event, error) {

	event := &Event{}

	// Read lines until we get a complete event (empty line delimiter)
	for s.scanner.Scan() {
		if s.scanner.Err() != nil {
			return nil, s.scanner.Err()
		}
		line := s.scanner.Text()

		// Empty line indicates end of event
		if line == "" {
			break
		}

		// Skip comment lines
		if strings.HasPrefix(line, ":") {
			continue
		}

		if before, after, ok := strings.Cut(line, ":"); ok {
			field := before
			value := strings.TrimSpace(after)

			switch field {
			case "data":
				event.Data = value
			case "event":
				event.Event = value
			case "id":
				event.ID = value
			case "retry":
				event.Retry = value
			}
		}
	}

	// TODO: could be more complicated in reality.
	if event.Event == "" && event.Data == "" {
		return nil, io.EOF
	}

	return event, nil
}

func (s *SSEStream) Close() error {
	return s.reader.Close()
}

func Stream(client *http.Client, req *http.Request) (*SSEStream, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	return &SSEStream{
		reader:  resp.Body,
		scanner: bufio.NewScanner(resp.Body),
	}, nil
}
