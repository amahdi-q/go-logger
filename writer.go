package logger

import (
	"fmt"
	"strings"
	"sync"
)

// Writer writes to the daily file of one folder. It is safe for concurrent use.
type Writer struct {
	l      *Logger
	folder string
	short  string
}

// Debug, Info, Warn and Error write one line straight away.
func (w *Writer) Debug(msg string) { w.log(LevelDebug, msg) }
func (w *Writer) Info(msg string)  { w.log(LevelInfo, msg) }
func (w *Writer) Warn(msg string)  { w.log(LevelWarn, msg) }
func (w *Writer) Error(msg string) { w.log(LevelError, msg) }

func (w *Writer) Debugf(format string, a ...any) { w.log(LevelDebug, fmt.Sprintf(format, a...)) }
func (w *Writer) Infof(format string, a ...any)  { w.log(LevelInfo, fmt.Sprintf(format, a...)) }
func (w *Writer) Warnf(format string, a ...any)  { w.log(LevelWarn, fmt.Sprintf(format, a...)) }
func (w *Writer) Errorf(format string, a ...any) { w.log(LevelError, fmt.Sprintf(format, a...)) }

// Field writes "label: value" as an info line. Config.Mask is applied to value.
func (w *Writer) Field(label string, value any) {
	w.log(LevelInfo, label+": "+w.l.mask(label, value))
}

// Entry starts a group of lines under a title, e.g. Entry("New role").
// Nothing is written until End is called; then the title and all lines are written together,
// so entries from requests running at the same time never mix. Use `defer e.End()`.
func (w *Writer) Entry(title string) *Entry {
	t := w.l.now().In(w.l.cfg.Location)
	bar := strings.Repeat("=", 80)
	e := &Entry{w: w}
	e.buf.WriteString(fmt.Sprintf("%s\n[%s] %s\n%s\n", bar, t.Format(w.l.cfg.TimeFormat), strings.ToUpper(title), bar))
	return e
}

func (w *Writer) log(lv Level, msg string) {
	if lv < w.l.cfg.MinLevel {
		return
	}
	t := w.l.now().In(w.l.cfg.Location)
	w.l.write(w.l.path(w.folder, w.short, t), w.l.line(t, lv, msg))
}

func (l *Logger) mask(label string, value any) string {
	v := fmt.Sprint(value)
	if l.cfg.Mask != nil {
		v = l.cfg.Mask(label, v)
	}
	return v
}

// Entry is a group of lines with a title, written in one piece by End.
// An Entry is safe for concurrent use, but is usually used by one request.
type Entry struct {
	w     *Writer
	mu    sync.Mutex
	buf   strings.Builder
	ended bool
}

func (e *Entry) Debug(msg string) { e.add(LevelDebug, msg) }
func (e *Entry) Info(msg string)  { e.add(LevelInfo, msg) }
func (e *Entry) Warn(msg string)  { e.add(LevelWarn, msg) }
func (e *Entry) Error(msg string) { e.add(LevelError, msg) }

func (e *Entry) Debugf(format string, a ...any) { e.add(LevelDebug, fmt.Sprintf(format, a...)) }
func (e *Entry) Infof(format string, a ...any)  { e.add(LevelInfo, fmt.Sprintf(format, a...)) }
func (e *Entry) Warnf(format string, a ...any)  { e.add(LevelWarn, fmt.Sprintf(format, a...)) }
func (e *Entry) Errorf(format string, a ...any) { e.add(LevelError, fmt.Sprintf(format, a...)) }

// Field adds "label: value" as an info line. Config.Mask is applied to value.
func (e *Entry) Field(label string, value any) {
	e.add(LevelInfo, label+": "+e.w.l.mask(label, value))
}

// Payload adds a multi-line body (JSON, XML ...) indented under a label.
func (e *Entry) Payload(label, body string) {
	if LevelInfo < e.w.l.cfg.MinLevel {
		return
	}
	t := e.w.l.now().In(e.w.l.cfg.Location)
	var b strings.Builder
	b.WriteString(e.w.l.line(t, LevelInfo, label+":"))
	for _, ln := range strings.Split(strings.TrimRight(body, "\r\n"), "\n") {
		b.WriteString("    ")
		b.WriteString(strings.TrimRight(ln, "\r"))
		b.WriteString("\n")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.ended {
		e.buf.WriteString(b.String())
	}
}

// End writes the entry to the file. Calling it again does nothing; lines added after End are dropped.
func (e *Entry) End() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ended {
		return
	}
	e.ended = true
	e.buf.WriteString("\n")
	t := e.w.l.now().In(e.w.l.cfg.Location)
	e.w.l.write(e.w.l.path(e.w.folder, e.w.short, t), e.buf.String())
}

func (e *Entry) add(lv Level, msg string) {
	if lv < e.w.l.cfg.MinLevel {
		return
	}
	t := e.w.l.now().In(e.w.l.cfg.Location)
	line := e.w.l.line(t, lv, msg)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.ended {
		e.buf.WriteString(line)
	}
}
