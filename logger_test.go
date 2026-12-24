package jlog

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func swapSink(t *testing.T, s sink) sink {
	t.Helper()
	sinkMu.Lock()
	old := out
	out = s
	sinkMu.Unlock()
	t.Cleanup(func() {
		sinkMu.Lock()
		out = old
		sinkMu.Unlock()
	})
	return old
}

func capture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	swapSink(t, &consoleSink{w: &buf})
	setLevel(t, levelDebug)
	return &buf
}

func setLevel(t *testing.T, lvl level) {
	t.Helper()
	old := minLevel.Load()
	minLevel.Store(int32(lvl))
	t.Cleanup(func() {
		minLevel.Store(old)
	})
}

func thisLoc() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	sep := string(filepath.Separator)
	dir := filepath.Base(filepath.Dir(file))
	if dir == "." || dir == sep {
		return filepath.Base(file)
	}
	return dir + "/" + filepath.Base(file)
}

func TestConsoleFormat(t *testing.T) {
	buf := capture(t)
	loc := thisLoc()

	Infof("hello %s", "world")

	re := regexp.MustCompile(
		`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}(Z|[+-]\d{2}:\d{2}) INF: ` +
			regexp.QuoteMeta(loc) + `:\d+: hello world\n$`,
	)
	if got := buf.String(); !re.MatchString(got) {
		t.Fatalf("unexpected output: %q", got)
	}
}

func TestArgsFormatting(t *testing.T) {
	buf := capture(t)
	loc := thisLoc()

	Info("a", 1, "b")

	re := regexp.MustCompile(`INF: ` + regexp.QuoteMeta(loc) + `:\d+: a 1 b\n$`)
	if got := buf.String(); !re.MatchString(got) {
		t.Fatalf("unexpected output: %q", got)
	}
}

func TestLevelFilter(t *testing.T) {
	buf := capture(t)
	setLevel(t, levelWarning)

	Debug("debug-msg")
	Infof("info-msg %d", 1)
	Notice("notice-msg")
	Warning("warning-msg")
	Error("error-msg")

	got := buf.String()
	for _, want := range []string{"WRN: ", "warning-msg", "ERR: ", "error-msg"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	for _, unwanted := range []string{"debug-msg", "info-msg", "notice-msg", "DBG: ", "INF: ", "NTC: "} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("unexpected %q in %q", unwanted, got)
		}
	}
	if lines := strings.Count(got, "\n"); lines != 2 {
		t.Fatalf("got %d lines, want 2: %q", lines, got)
	}
}

func TestRecover(t *testing.T) {
	buf := capture(t)

	Recover(func() { panic("boom") })

	got := buf.String()
	for _, want := range []string{"CRT: ", "boom", "goroutine ", "runtime/debug.Stack"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}

func TestConcurrent(t *testing.T) {
	buf := capture(t)
	const (
		goroutines = 8
		perG       = 50
	)

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				Infof("g=%d i=%d", g, i)
			}
		}(g)
	}
	wg.Wait()

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != goroutines*perG {
		t.Fatalf("got %d lines, want %d", len(lines), goroutines*perG)
	}
	re := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}(Z|[+-]\d{2}:\d{2}) INF: `)
	for i, line := range lines {
		if !re.MatchString(line) || !strings.Contains(line, "g=") {
			t.Fatalf("corrupted line %d: %q", i, line)
		}
	}
}

func TestParseLevel(t *testing.T) {
	cases := []struct {
		in   string
		want level
		ok   bool
	}{
		{"debug", levelDebug, true},
		{" INFO ", levelInfo, true},
		{"notice", levelNotice, true},
		{"warn", levelWarning, true},
		{"warning", levelWarning, true},
		{"err", levelError, true},
		{"error", levelError, true},
		{"crit", levelCrit, true},
		{"critical", levelCrit, true},
		{"alert", levelAlert, true},
		{"emerg", levelEmerg, true},
		{"emergency", levelEmerg, true},
		{"fatal", levelEmerg, true},
		{"bogus", levelDebug, false},
	}
	for _, tc := range cases {
		got, ok := parseLevel(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parseLevel(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSyslogRequested(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"none", nil, false},
		{"JLOGSD", map[string]string{"JLOGSD": "1"}, true},
		{"INVOCATION_ID", map[string]string{"INVOCATION_ID": "abc"}, true},
		{"JOURNAL_STREAM", map[string]string{"JOURNAL_STREAM": "8:123"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("JLOGSD", "")
			t.Setenv("INVOCATION_ID", "")
			t.Setenv("JOURNAL_STREAM", "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if got := syslogRequested(); got != tc.want {
				t.Fatalf("syslogRequested() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCloseConsole(t *testing.T) {
	capture(t)
	if err := Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}
}

func TestFatal(t *testing.T) {
	if os.Getenv("JLOG_TEST_FATAL") == "1" {
		Fatal("fatal-message")
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestFatal$")
	cmd.Env = cleanEnv(os.Environ(),
		"JLOGSD", "INVOCATION_ID", "JOURNAL_STREAM", "JLOG_LEVEL", "JLOG_TEST_FATAL",
	)
	cmd.Env = append(cmd.Env, "JLOG_TEST_FATAL=1")

	out, err := cmd.Output()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("Fatal exit = %v, want exit status 1; output: %s", err, out)
	}
	loc := thisLoc()
	re := regexp.MustCompile(
		`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}(Z|[+-]\d{2}:\d{2}) EMR: ` +
			regexp.QuoteMeta(loc) + `:\d+: fatal-message\n`,
	)
	if got := string(out); !re.MatchString(got) {
		t.Fatalf("unexpected output: %q", got)
	}
}

func cleanEnv(env []string, drop ...string) []string {
	dropSet := make(map[string]struct{}, len(drop))
	for _, k := range drop {
		dropSet[k] = struct{}{}
	}
	res := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if _, ok := dropSet[k]; ok {
			continue
		}
		res = append(res, kv)
	}
	return res
}
