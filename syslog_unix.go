//go:build !windows && !plan9

package jlog

import "log/syslog"

type syslogWriter interface {
	Emerg(m string) error
	Alert(m string) error
	Crit(m string) error
	Err(m string) error
	Warning(m string) error
	Notice(m string) error
	Info(m string) error
	Debug(m string) error
	Close() error
}

type syslogSink struct {
	w syslogWriter
}

func (s *syslogSink) write(lvl level, line []byte) {
	msg := string(line)
	switch lvl {
	case levelEmerg:
		_ = s.w.Emerg(msg)
	case levelAlert:
		_ = s.w.Alert(msg)
	case levelCrit:
		_ = s.w.Crit(msg)
	case levelError:
		_ = s.w.Err(msg)
	case levelWarning:
		_ = s.w.Warning(msg)
	case levelNotice:
		_ = s.w.Notice(msg)
	case levelInfo:
		_ = s.w.Info(msg)
	case levelDebug:
		_ = s.w.Debug(msg)
	}
}

func (*syslogSink) timestamp() bool { return false }
func (s *syslogSink) close() error  { return s.w.Close() }

func openSyslog() (sink, error) {
	w, err := syslog.New(syslog.LOG_USER|syslog.LOG_INFO, "")
	if err != nil {
		return nil, err
	}
	return &syslogSink{w: w}, nil
}
