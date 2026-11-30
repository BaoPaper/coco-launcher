package applog

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

var mu sync.Mutex

// Infof writes a timestamped informational log line to stderr.
func Infof(scope, format string, args ...any) {
	write(scope, fmt.Sprintf(format, args...))
}

// Errorf writes a timestamped error log line to stderr.
func Errorf(scope, format string, args ...any) {
	write(scope, "ERROR: "+fmt.Sprintf(format, args...))
}

// Line writes a process or component log line to stderr, preserving existing timestamps if present.
func Line(scope, line string) {
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return
	}
	if hasLeadingTimestamp(line) {
		mu.Lock()
		fmt.Fprintf(os.Stderr, "[%s] %s\n", scope, line)
		mu.Unlock()
		return
	}
	write(scope, line)
}

func write(scope, msg string) {
	ts := time.Now().Format("15:04:05")
	mu.Lock()
	fmt.Fprintf(os.Stderr, "[%s] [%s] %s\n", ts, scope, msg)
	mu.Unlock()
}

func hasLeadingTimestamp(s string) bool {
	return len(s) >= 10 && s[0] == '[' && s[9] == ']' && s[3] == ':' && s[6] == ':'
}
