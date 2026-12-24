//go:build windows || plan9

package jlog

import "errors"

func openSyslog() (sink, error) {
	return nil, errors.New("syslog is not supported on this platform")
}
