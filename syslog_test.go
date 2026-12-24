//go:build !windows && !plan9

package jlog

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

type syslogEntry struct {
	method string
	msg    string
}

type fakeSyslog struct {
	mu      sync.Mutex
	entries []syslogEntry
	closed  int
}

func (f *fakeSyslog) record(method, msg string) error {
	f.mu.Lock()
	f.entries = append(f.entries, syslogEntry{method: method, msg: msg})
	f.mu.Unlock()
	return nil
}

func (f *fakeSyslog) Emerg(m string) error   { return f.record("Emerg", m) }
func (f *fakeSyslog) Alert(m string) error   { return f.record("Alert", m) }
func (f *fakeSyslog) Crit(m string) error    { return f.record("Crit", m) }
func (f *fakeSyslog) Err(m string) error     { return f.record("Err", m) }
func (f *fakeSyslog) Warning(m string) error { return f.record("Warning", m) }
func (f *fakeSyslog) Notice(m string) error  { return f.record("Notice", m) }
func (f *fakeSyslog) Info(m string) error    { return f.record("Info", m) }
func (f *fakeSyslog) Debug(m string) error   { return f.record("Debug", m) }

func (f *fakeSyslog) Close() error {
	f.mu.Lock()
	f.closed++
	f.mu.Unlock()
	return nil
}

func TestSyslogSink(t *testing.T) {
	f := &fakeSyslog{}
	swapSink(t, &syslogSink{w: f})
	setLevel(t, levelDebug)

	levels := []struct {
		method string
		log    func(...any)
	}{
		{"Emerg", Emerg},
		{"Alert", Alert},
		{"Crit", Crit},
		{"Err", Error},
		{"Warning", Warning},
		{"Notice", Notice},
		{"Info", Info},
		{"Debug", Debug},
	}
	for i, tc := range levels {
		tc.log(fmt.Sprintf("msg-%d", i))
	}

	f.mu.Lock()
	entries := append([]syslogEntry(nil), f.entries...)
	f.mu.Unlock()
	if len(entries) != len(levels) {
		t.Fatalf("got %d syslog entries, want %d", len(entries), len(levels))
	}
	for i, tc := range levels {
		e := entries[i]
		if e.method != tc.method {
			t.Errorf("level %d: method = %q, want %q", i, e.method, tc.method)
		}
		// В syslog-режиме временной метки в сообщении нет, только префикс уровня.
		if !strings.HasPrefix(e.msg, levelPrefix[level(i)]) {
			t.Errorf("level %d: msg = %q, want prefix %q without timestamp", i, e.msg, levelPrefix[level(i)])
		}
		if !strings.Contains(e.msg, fmt.Sprintf("msg-%d", i)) {
			t.Errorf("level %d: msg = %q, missing message", i, e.msg)
		}
	}

	if err := Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}
	f.mu.Lock()
	closed := f.closed
	f.mu.Unlock()
	if closed != 1 {
		t.Fatalf("syslog close count = %d, want 1", closed)
	}
}
