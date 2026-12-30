package session

import (
	"errors"
	"log/slog"
	"net"
	"regexp"
	"sync/atomic"
)

// sessionEnd logs, once and without debug logs, why a session ends.
type sessionEnd struct {
	log  *slog.Logger // without the address of the client; nil logs nothing
	name string
	told atomic.Bool
}

// because logs that the session ends because of err. Only the first cause counts: what follows comes from it.
func (e *sessionEnd) because(what string, err error) {
	if e.log == nil || e.told.Swap(true) {
		return
	}
	e.log.Info("session ended", "name", e.name, "by", what, "cause", endCause(err))
}

var addresses = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b|(?:[0-9a-fA-F]{0,4}:){2,7}[0-9a-fA-F]{0,4}`)

// endCause is the text of err without the addresses of the connection.
func endCause(err error) string {
	if err == nil {
		return ""
	}
	for op := (*net.OpError)(nil); errors.As(err, &op) && op.Err != nil; {
		err = op.Err
	}
	text := []rune(addresses.ReplaceAllString(err.Error(), "(address)"))
	if len(text) > 300 {
		text = append(text[:300], '…')
	}
	return string(text)
}
