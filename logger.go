package logger

import (
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Level is the severity of a log line.
type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

// String returns the tag written in the file, e.g. "INFO".
func (lv Level) String() string {
	switch lv {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return fmt.Sprintf("LEVEL(%d)", int(lv))
	}
}

// Config controls where and how log files are written. Only Dir is required.
type Config struct {
	// Dir is the root folder for all log files, e.g. `C:\PIELogs` or "/var/log/myapp". Required.
	// It is created if it doesn't exist.
	Dir string

	// DirLayout is the folder path under Dir. Tokens: {folder} {yyyy} {mm} {dd} {hh}.
	// Default: "{folder}/{yyyy}/{mm}"  (one folder per month).
	DirLayout string

	// FileName is the file name without extension. Tokens: {name} {folder} {yyyy} {mm} {dd} {hh}.
	// {name} is the last part of the folder in lower case ("Services/STC" -> "stc").
	// Default: "{name}_{yyyy}-{mm}-{dd}"  (one file per day).
	FileName string

	// FileExt is added to every file name. Default: ".txt".
	FileExt string

	// TimeFormat is the Go time layout at the start of each line. Default: "02/01/2006 15:04:05".
	TimeFormat string

	// Location is the time zone used for line times and for the date folders and files.
	// Default: time.Local. For example: time.LoadLocation("Asia/Bahrain").
	Location *time.Location

	// MinLevel drops lines below this level. Default: LevelDebug (keep everything).
	MinLevel Level

	// KeepDays deletes log files not written to for more than this many days.
	// 0 (the default) means never delete anything.
	// Only files ending in FileExt inside Dir are ever deleted.
	KeepDays int

	// CleanupEvery is how often old files are checked when KeepDays > 0. Default: 1 hour.
	CleanupEvery time.Duration

	// Mask, if set, is applied to every Field value, e.g. to hide card or CPR numbers.
	Mask func(label, value string) string

	// OnError is called when a line can't be written (disk full, no permission ...).
	// Default: print to stderr. Logging never panics and never returns errors to the caller.
	OnError func(err error)
}

// Logger writes log files under Config.Dir. It is safe for concurrent use.
// Create one with New and share it across the application.
type Logger struct {
	cfg   Config
	now   func() time.Time
	locks [64]sync.Mutex // per-file locks, picked by hashing the path

	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// New checks cfg, fills in defaults, creates Dir and, when KeepDays > 0,
// starts removing old files in the background. Call Close when the program ends.
func New(cfg Config) (*Logger, error) {
	return newLogger(cfg, time.Now, true)
}

// newLogger is New with a replaceable clock and an option to skip the
// background cleanup (both used by tests).
func newLogger(cfg Config, now func() time.Time, background bool) (*Logger, error) {
	if strings.TrimSpace(cfg.Dir) == "" {
		return nil, errors.New("logger: Config.Dir is required")
	}
	if cfg.KeepDays < 0 {
		return nil, errors.New("logger: Config.KeepDays can't be negative (use 0 to keep files forever)")
	}
	if cfg.DirLayout == "" {
		cfg.DirLayout = "{folder}/{yyyy}/{mm}"
	}
	if cfg.FileName == "" {
		cfg.FileName = "{name}_{yyyy}-{mm}-{dd}"
	}
	if cfg.FileExt == "" {
		cfg.FileExt = ".txt"
	}
	if !strings.HasPrefix(cfg.FileExt, ".") {
		cfg.FileExt = "." + cfg.FileExt
	}
	if cfg.TimeFormat == "" {
		cfg.TimeFormat = "02/01/2006 15:04:05"
	}
	if cfg.Location == nil {
		cfg.Location = time.Local
	}
	if cfg.CleanupEvery <= 0 {
		cfg.CleanupEvery = time.Hour
	}
	if cfg.OnError == nil {
		cfg.OnError = func(err error) { fmt.Fprintln(os.Stderr, "logger:", err) }
	}

	dir, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return nil, fmt.Errorf("logger: Config.Dir: %w", err)
	}
	cfg.Dir = dir
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("logger: create %s: %w", cfg.Dir, err)
	}

	l := &Logger{cfg: cfg, now: now, stop: make(chan struct{}), done: make(chan struct{})}
	if cfg.KeepDays > 0 && background {
		go l.cleanupLoop()
	} else {
		close(l.done)
	}
	return l, nil
}

// Close stops the background cleanup. Writing after Close still works.
// It is safe to call more than once.
func (l *Logger) Close() error {
	l.stopOnce.Do(func() { close(l.stop) })
	<-l.done
	return nil
}

// Folder returns a Writer for one area of the application, e.g. "Roles", "Users" or "Services/STC".
// Each folder gets its own daily file. Folder names may contain letters, digits, spaces, '_', '-' and '.',
// with "/" between levels.
func (l *Logger) Folder(name string) (*Writer, error) {
	if err := validFolder(name); err != nil {
		return nil, err
	}
	parts := strings.Split(name, "/")
	return &Writer{l: l, folder: name, short: strings.ToLower(parts[len(parts)-1])}, nil
}

// Dir returns the absolute root folder the logger writes to.
func (l *Logger) Dir() string { return l.cfg.Dir }

// path is the file for folder at time t.
func (l *Logger) path(folder, short string, t time.Time) string {
	r := strings.NewReplacer(
		"{folder}", folder,
		"{name}", short,
		"{yyyy}", t.Format("2006"),
		"{mm}", t.Format("01"),
		"{dd}", t.Format("02"),
		"{hh}", t.Format("15"),
	)
	return filepath.Join(l.cfg.Dir, filepath.FromSlash(r.Replace(l.cfg.DirLayout)), r.Replace(l.cfg.FileName)+l.cfg.FileExt)
}

func (l *Logger) line(t time.Time, lv Level, msg string) string {
	return fmt.Sprintf("[%s] %-5s %s\n", t.Format(l.cfg.TimeFormat), lv, msg)
}

// write appends text to path in one call, creating folders as needed.
// The file is opened and closed each time, so files can be moved or read while the program runs.
func (l *Logger) write(path, text string) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(path))
	mu := &l.locks[h.Sum32()%uint32(len(l.locks))]
	mu.Lock()
	defer mu.Unlock()

	f, err := openAppend(path)
	if errors.Is(err, os.ErrNotExist) {
		// the cleanup may have just removed this (empty) folder: create it again and retry once
		f, err = openAppend(path)
	}
	if err != nil {
		l.cfg.OnError(err)
		return
	}
	if _, err := f.WriteString(text); err != nil {
		l.cfg.OnError(err)
	}
	if err := f.Close(); err != nil {
		l.cfg.OnError(err)
	}
}

func openAppend(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
}

var safeSegment = regexp.MustCompile(`^[A-Za-z0-9 _.\-]+$`)

// validFolder rejects names that could leave Dir or aren't valid folder names on Windows and Linux.
func validFolder(name string) error {
	if name == "" {
		return errors.New("logger: folder name is required")
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." || seg == ".." || !safeSegment.MatchString(seg) || strings.TrimSpace(seg) != seg {
			return fmt.Errorf("logger: invalid folder name %q", name)
		}
	}
	return nil
}
