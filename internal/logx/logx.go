package logx

import (
	"io"
	"strings"
)

type Logger struct {
	w io.Writer
}

func New(w io.Writer) *Logger {
	return &Logger{w: w}
}

func (l *Logger) log(level, msg string, kv ...string) {
	var sb strings.Builder
	sb.WriteString(level)
	sb.WriteString(" ")
	sb.WriteString(msg)
	for i := 0; i+1 < len(kv); i += 2 {
		sb.WriteString(" ")
		sb.WriteString(kv[i])
		sb.WriteString("=")
		sb.WriteString(kv[i+1])
	}
	sb.WriteString("\n")
	l.w.Write([]byte(sb.String()))
}

func (l *Logger) Info(msg string, kv ...string) {
	l.log("INFO", msg, kv...)
}

func (l *Logger) Warn(msg string, kv ...string) {
	l.log("WARN", msg, kv...)
}

func (l *Logger) Error(msg string, kv ...string) {
	l.log("ERROR", msg, kv...)
}
