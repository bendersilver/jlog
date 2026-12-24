// Package jlog provides simple leveled logging.
//
// Вывод выбирается автоматически: если процесс запущен под systemd
// (заданы INVOCATION_ID или JOURNAL_STREAM) либо установлена переменная
// JLOGSD, логи пишутся в syslog; иначе — в stdout с временной меткой.
// Минимальный уровень задаётся JLOG_LEVEL (debug, info, notice, warning,
// error, crit, alert, emerg); по умолчанию debug.
package jlog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type level int32

// Порядок совпадает с syslog.LOG_EMERG..syslog.LOG_DEBUG: меньше — важнее.
const (
	levelEmerg level = iota
	levelAlert
	levelCrit
	levelError
	levelWarning
	levelNotice
	levelInfo
	levelDebug
)

const levelCount = int(levelDebug) + 1

var levelPrefix = [levelCount]string{
	levelEmerg:   "EMR: ",
	levelAlert:   "ALR: ",
	levelCrit:    "CRT: ",
	levelError:   "ERR: ",
	levelWarning: "WRN: ",
	levelNotice:  "NTC: ",
	levelInfo:    "INF: ",
	levelDebug:   "DBG: ",
}

const timeLayout = "2006-01-02T15:04:05.000Z07:00"

type sink interface {
	write(lvl level, line []byte)
	timestamp() bool
	close() error
}

type consoleSink struct {
	w io.Writer
}

func (s *consoleSink) write(_ level, line []byte) {
	_, _ = s.w.Write(line)
}

func (*consoleSink) timestamp() bool { return true }
func (*consoleSink) close() error    { return nil }

var (
	sinkMu sync.RWMutex
	out    sink = &consoleSink{w: os.Stdout}

	// Пишем строками целиком: без этого вывод из горутин может перемешаться.
	writeMu sync.Mutex

	minLevel atomic.Int32

	bufPool = sync.Pool{
		New: func() any {
			b := make([]byte, 0, 256)
			return &b
		},
	}
)

func init() {
	lvl := levelDebug
	if v := strings.TrimSpace(os.Getenv("JLOG_LEVEL")); v != "" {
		parsed, ok := parseLevel(v)
		if !ok {
			fmt.Fprintf(os.Stderr, "jlog: unknown JLOG_LEVEL %q, using debug\n", v)
		}
		lvl = parsed
	}
	minLevel.Store(int32(lvl))

	if syslogRequested() {
		s, err := openSyslog()
		if err == nil {
			setSink(s)
			return
		}
		fmt.Fprintf(os.Stderr, "jlog: syslog unavailable: %v; using stdout\n", err)
	}

	setSink(&consoleSink{w: os.Stdout})
}

func parseLevel(s string) (level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "emerg", "emergency", "fatal":
		return levelEmerg, true
	case "alert":
		return levelAlert, true
	case "crit", "critical":
		return levelCrit, true
	case "err", "error":
		return levelError, true
	case "warn", "warning":
		return levelWarning, true
	case "notice":
		return levelNotice, true
	case "info":
		return levelInfo, true
	case "debug":
		return levelDebug, true
	default:
		return levelDebug, false
	}
}

func syslogRequested() bool {
	if os.Getenv("JLOGSD") != "" {
		return true
	}
	return os.Getenv("INVOCATION_ID") != "" || os.Getenv("JOURNAL_STREAM") != ""
}

func setSink(s sink) {
	sinkMu.Lock()
	out = s
	sinkMu.Unlock()
}

func getSink() sink {
	sinkMu.RLock()
	s := out
	sinkMu.RUnlock()
	return s
}

func enabled(lvl level) bool {
	return lvl <= level(minLevel.Load())
}

// acquireLine берёт буфер из пула и пишет в него заголовок; finish возвращает
// буфер в пул. Вызывающий дописывает сообщение между ними.
func acquireLine(lvl level, file string, line int, ok bool) (*[]byte, sink) {
	s := getSink()
	p := bufPool.Get().(*[]byte)
	b := (*p)[:0]
	if s.timestamp() {
		b = time.Now().AppendFormat(b, timeLayout)
		b = append(b, ' ')
	}
	b = append(b, levelPrefix[lvl]...)
	b = appendCaller(b, file, line, ok)
	*p = b
	return p, s
}

func finish(lvl level, p *[]byte, s sink) {
	b := *p
	if len(b) == 0 || b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	writeMu.Lock()
	s.write(lvl, b)
	writeMu.Unlock()
	*p = b
	bufPool.Put(p)
}

func appendCaller(b []byte, file string, line int, ok bool) []byte {
	if !ok || file == "" {
		return b
	}
	sep := string(filepath.Separator)
	if dir := filepath.Base(filepath.Dir(file)); dir != "." && dir != sep {
		b = append(b, dir...)
		b = append(b, '/')
	}
	b = append(b, filepath.Base(file)...)
	b = append(b, ':')
	b = strconv.AppendInt(b, int64(line), 10)
	b = append(b, ':', ' ')
	return b
}

func writeArgs(lvl level, args ...any) {
	if !enabled(lvl) {
		return
	}
	_, file, line, ok := runtime.Caller(2)
	p, s := acquireLine(lvl, file, line, ok)
	*p = fmt.Appendln(*p, args...)
	finish(lvl, p, s)
}

func writeFormat(lvl level, format string, args ...any) {
	if !enabled(lvl) {
		return
	}
	_, file, line, ok := runtime.Caller(2)
	p, s := acquireLine(lvl, file, line, ok)
	*p = fmt.Appendf(*p, format, args...)
	finish(lvl, p, s)
}

// Fatal пишет сообщение на уровне Emerg и завершает процесс с кодом 1.
func Fatal(a ...any) {
	writeArgs(levelEmerg, a...)
	os.Exit(1)
}

// Fatalf пишет отформатированное сообщение на уровне Emerg и завершает процесс с кодом 1.
func Fatalf(format string, a ...any) {
	writeFormat(levelEmerg, format, a...)
	os.Exit(1)
}

func Emerg(a ...any)                   { writeArgs(levelEmerg, a...) }
func Emergf(format string, a ...any)   { writeFormat(levelEmerg, format, a...) }
func Alert(a ...any)                   { writeArgs(levelAlert, a...) }
func Alertf(format string, a ...any)   { writeFormat(levelAlert, format, a...) }
func Crit(a ...any)                    { writeArgs(levelCrit, a...) }
func Critf(format string, a ...any)    { writeFormat(levelCrit, format, a...) }
func Error(a ...any)                   { writeArgs(levelError, a...) }
func Errorf(format string, a ...any)   { writeFormat(levelError, format, a...) }
func Warning(a ...any)                 { writeArgs(levelWarning, a...) }
func Warningf(format string, a ...any) { writeFormat(levelWarning, format, a...) }
func Notice(a ...any)                  { writeArgs(levelNotice, a...) }
func Noticef(format string, a ...any)  { writeFormat(levelNotice, format, a...) }
func Info(a ...any)                    { writeArgs(levelInfo, a...) }
func Infof(format string, a ...any)    { writeFormat(levelInfo, format, a...) }
func Debug(a ...any)                   { writeArgs(levelDebug, a...) }
func Debugf(format string, a ...any)   { writeFormat(levelDebug, format, a...) }

// Recover вызывает f, перехватывает панику и пишет её со стеком на уровне Crit.
func Recover(f func()) {
	_, file, line, ok := runtime.Caller(1)
	defer func() {
		r := recover()
		if r == nil || !enabled(levelCrit) {
			return
		}
		p, s := acquireLine(levelCrit, file, line, ok)
		*p = fmt.Appendf(*p, "%v\n%s", r, debug.Stack())
		finish(levelCrit, p, s)
	}()
	f()
}

// Close закрывает текущее соединение с syslog; при следующей записи syslog
// переподключится. Для stdout-режима ничего не делает.
func Close() error {
	s := getSink()
	writeMu.Lock()
	defer writeMu.Unlock()
	return s.close()
}
