package logger

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var bahrain = time.FixedZone("Asia/Bahrain", 3*60*60)

// clock is a fake time source that tests can move forward safely.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time   { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Set(t time.Time)  { c.mu.Lock(); defer c.mu.Unlock(); c.t = t }
func newClock(t time.Time) *clock { return &clock{t: t} }

// newTest returns a logger writing to a temp folder with a fixed clock.
func newTest(t *testing.T, cfg Config, now time.Time) *Logger {
	t.Helper()
	return newTestClock(t, cfg, newClock(now))
}

func newTestClock(t *testing.T, cfg Config, c *clock) *Logger {
	t.Helper()
	cfg.Dir = t.TempDir()
	if cfg.Location == nil {
		cfg.Location = bahrain
	}
	var mu sync.Mutex
	var writeErrs []error
	cfg.OnError = func(err error) { mu.Lock(); writeErrs = append(writeErrs, err); mu.Unlock() }
	// no background cleanup: tests call Cleanup themselves, so results are predictable
	l, err := newLogger(cfg, c.Now, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, e := range writeErrs {
			t.Errorf("unexpected write error: %v", e)
		}
	})
	return l
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustFolder(t *testing.T, l *Logger, name string) *Writer {
	t.Helper()
	w, err := l.Folder(name)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestDefaultLayoutOneFilePerFolderPerDay(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 2, 11, 0, bahrain)
	l := newTest(t, Config{}, now)
	roles := mustFolder(t, l, "Roles")

	roles.Info("info line")
	roles.Warn("warn line")
	roles.Error("error line")

	path := filepath.Join(l.Dir(), "Roles", "2026", "12", "roles_2026-12-08.txt")
	got := read(t, path)
	for _, want := range []string{
		"[08/12/2026 15:02:11] INFO  info line\n",
		"[08/12/2026 15:02:11] WARN  warn line\n",
		"[08/12/2026 15:02:11] ERROR error line\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	// errors stay in the same file: nothing else was created
	var files []string
	_ = filepath.WalkDir(l.Dir(), func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 1 {
		t.Errorf("want exactly 1 file, got %v", files)
	}
}

func TestNewDayNewFile(t *testing.T) {
	day1 := time.Date(2026, 12, 31, 23, 59, 0, 0, bahrain)
	c := newClock(day1)
	l := newTestClock(t, Config{}, c)
	w := mustFolder(t, l, "Users")

	w.Info("last minute of the year")
	c.Set(day1.Add(2 * time.Minute))
	w.Info("first minute of the new year")

	for _, p := range []string{
		filepath.Join(l.Dir(), "Users", "2026", "12", "users_2026-12-31.txt"),
		filepath.Join(l.Dir(), "Users", "2027", "01", "users_2027-01-01.txt"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected %s: %v", p, err)
		}
	}
}

func TestEntryIsWrittenTogetherWithTitle(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 3, 40, 0, bahrain)
	l := newTest(t, Config{}, now)
	roles := mustFolder(t, l, "Roles")

	e := roles.Entry("New role")
	e.Field("By", "Ali Mahdi")
	e.Infof("Role created, id %d", 8)
	e.Payload("Request", "{\n  \"role_name\": \"Finance Viewer\"\n}")

	path := filepath.Join(l.Dir(), "Roles", "2026", "12", "roles_2026-12-08.txt")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("nothing should be written before End, stat err = %v", err)
	}

	e.End()
	e.End()             // second End does nothing
	e.Info("after end") // dropped

	got := read(t, path)
	want := strings.Repeat("=", 80) + "\n" +
		"[08/12/2026 15:03:40] NEW ROLE\n" +
		strings.Repeat("=", 80) + "\n" +
		"[08/12/2026 15:03:40] INFO  By: Ali Mahdi\n" +
		"[08/12/2026 15:03:40] INFO  Role created, id 8\n" +
		"[08/12/2026 15:03:40] INFO  Request:\n" +
		"    {\n" +
		"      \"role_name\": \"Finance Viewer\"\n" +
		"    }\n" +
		"\n"
	if got != want {
		t.Errorf("entry mismatch.\nwant:\n%s\ngot:\n%s", want, got)
	}
}

func TestConcurrentEntriesNeverMix(t *testing.T) {
	l := newTest(t, Config{}, time.Date(2026, 12, 8, 10, 0, 0, 0, bahrain))
	w := mustFolder(t, l, "Roles")

	const n = 50
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e := w.Entry(fmt.Sprintf("request %03d", i))
			for j := 0; j < 5; j++ {
				e.Infof("request %03d line %d", i, j)
			}
			e.End()
		}(i)
	}
	wg.Wait()

	got := read(t, filepath.Join(l.Dir(), "Roles", "2026", "12", "roles_2026-12-08.txt"))
	blocks := strings.Split(strings.TrimSpace(got), "\n\n")
	if len(blocks) != n {
		t.Fatalf("want %d entries, got %d", n, len(blocks))
	}
	for _, b := range blocks {
		lines := strings.Split(b, "\n")
		title := lines[1] // "[time] REQUEST 007"
		id := strings.ToLower(title[strings.LastIndex(title, "REQUEST"):])
		for _, ln := range lines[3:] {
			if !strings.Contains(ln, id) {
				t.Fatalf("lines from different entries mixed:\n%s", b)
			}
		}
	}
}

func TestMinLevelAndMask(t *testing.T) {
	l := newTest(t, Config{
		MinLevel: LevelInfo,
		Mask: func(label, v string) string {
			if label == "CPR" {
				return strings.Repeat("*", len(v)-3) + v[len(v)-3:]
			}
			return v
		},
	}, time.Date(2026, 12, 8, 9, 0, 0, 0, bahrain))
	w := mustFolder(t, l, "Users")

	w.Debug("hidden")
	w.Field("CPR", "880112345")

	got := read(t, filepath.Join(l.Dir(), "Users", "2026", "12", "users_2026-12-08.txt"))
	if strings.Contains(got, "hidden") {
		t.Error("debug line should be dropped below MinLevel")
	}
	if !strings.Contains(got, "CPR: ******345") {
		t.Errorf("CPR not masked: %s", got)
	}
}

func TestNestedFolderAndCustomNames(t *testing.T) {
	l := newTest(t, Config{
		DirLayout: "{folder}/{yyyy}",
		FileName:  "{name}-{mm}{dd}",
		FileExt:   "log",
	}, time.Date(2026, 3, 5, 9, 0, 0, 0, bahrain))
	mustFolder(t, l, "Services/STC").Info("hello")

	p := filepath.Join(l.Dir(), "Services", "STC", "2026", "stc-0305.log")
	if _, err := os.Stat(p); err != nil {
		t.Errorf("expected %s: %v", p, err)
	}
}

func TestInvalidFolderNames(t *testing.T) {
	l := newTest(t, Config{}, time.Now())
	for _, name := range []string{"", "..", "../etc", "Roles/../..", "a//b", `C:\x`, "a:b", " Roles"} {
		if _, err := l.Folder(name); err == nil {
			t.Errorf("Folder(%q) should be rejected", name)
		}
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Error("missing Dir should fail")
	}
	if _, err := New(Config{Dir: t.TempDir(), KeepDays: -1}); err == nil {
		t.Error("negative KeepDays should fail")
	}
}

func TestKeepDaysZeroNeverDeletes(t *testing.T) {
	l := newTest(t, Config{KeepDays: 0}, time.Date(2026, 12, 8, 9, 0, 0, 0, bahrain))
	old := filepath.Join(l.Dir(), "Roles", "2020", "01", "roles_2020-01-01.txt")
	writeFile(t, old, time.Date(2020, 1, 1, 0, 0, 0, 0, bahrain))

	if n := l.Cleanup(); n != 0 {
		t.Errorf("Cleanup deleted %d files with KeepDays 0", n)
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("old file must be kept: %v", err)
	}
}

func TestKeepDaysDeletesOnlyOldLogFiles(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, bahrain)
	l := newTest(t, Config{KeepDays: 30}, now)

	old := filepath.Join(l.Dir(), "Roles", "2026", "10", "roles_2026-10-01.txt")
	recent := filepath.Join(l.Dir(), "Roles", "2026", "12", "roles_2026-12-01.txt")
	otherType := filepath.Join(l.Dir(), "Roles", "2026", "10", "notes.csv")
	writeFile(t, old, now.AddDate(0, 0, -60))
	writeFile(t, recent, now.AddDate(0, 0, -7))
	writeFile(t, otherType, now.AddDate(0, 0, -60))

	if n := l.Cleanup(); n != 1 {
		t.Errorf("want 1 file deleted, got %d", n)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Error("old log file should be deleted")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Error("recent log file must be kept")
	}
	if _, err := os.Stat(otherType); err != nil {
		t.Error("files that aren't log files must never be deleted")
	}
	if _, err := os.Stat(l.Dir()); err != nil {
		t.Error("the root folder must never be deleted")
	}
}

func TestCleanupRemovesEmptyFolders(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, bahrain)
	l := newTest(t, Config{KeepDays: 30}, now)
	old := filepath.Join(l.Dir(), "Users", "2025", "01", "users_2025-01-01.txt")
	writeFile(t, old, now.AddDate(-1, 0, 0))

	l.Cleanup()

	if _, err := os.Stat(filepath.Join(l.Dir(), "Users", "2025")); !errors.Is(err, os.ErrNotExist) {
		t.Error("empty year folder should be removed")
	}
}

func TestBackgroundCleanupDeletesOldFiles(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "Roles", "2020", "01", "roles_2020-01-01.txt")
	writeFile(t, old, time.Now().AddDate(-1, 0, 0))

	l, err := New(Config{Dir: dir, KeepDays: 30, CleanupEvery: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(old); errors.Is(err, os.ErrNotExist) {
			return // deleted by the background cleanup
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("background cleanup did not delete the old file")
}

func TestCloseIsSafeTwice(t *testing.T) {
	l, err := New(Config{Dir: t.TempDir(), KeepDays: 1, CleanupEvery: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	_ = l.Close()
	_ = l.Close()
}

func writeFile(t *testing.T, path string, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}
