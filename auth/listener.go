package auth

import (
	"fmt"

	"github.com/splitio/go-toolkit/v5/logging"
)

// LoggingAuthListener is an AuthListener that logs events
type LoggingAuthListener struct {
	logger logging.LoggerInterface
}

// NewLoggingAuthListener creates a new logging auth listener
func NewLoggingAuthListener(logger logging.LoggerInterface) *LoggingAuthListener {
	return &LoggingAuthListener{
		logger: logger,
	}
}

func (l *LoggingAuthListener) OnRequestStarted() {
	l.logger.Debug("Auth: credential requested")
}

func (l *LoggingAuthListener) OnReturnedFromStorage(credential *JwtCredential) {
	l.logger.Debug(fmt.Sprintf("Auth: returned cached credential (expires at %d)", credential.ExpiresAt))
}

func (l *LoggingAuthListener) OnExpiredOrInvalid() {
	l.logger.Debug("Auth: cached credential expired or invalid")
}

func (l *LoggingAuthListener) OnFetchStarted() {
	l.logger.Debug("Auth: fetching new credential")
}

func (l *LoggingAuthListener) OnFetchSucceeded(credential *JwtCredential) {
	l.logger.Info(fmt.Sprintf("Auth: successfully fetched credential (expires at %d, push enabled: %v)",
		credential.ExpiresAt, credential.PushEnabled))
}

func (l *LoggingAuthListener) OnFetchFailed(err error) {
	l.logger.Error(fmt.Sprintf("Auth: failed to fetch credential: %v", err))
}

func (l *LoggingAuthListener) OnInvalidated() {
	l.logger.Debug("Auth: credential invalidated")
}

var _ AuthListener = (*LoggingAuthListener)(nil)

// NoOpAuthListener is an AuthListener that does nothing
type NoOpAuthListener struct{}

func (n *NoOpAuthListener) OnRequestStarted()                        {}
func (n *NoOpAuthListener) OnReturnedFromStorage(*JwtCredential)     {}
func (n *NoOpAuthListener) OnExpiredOrInvalid()                      {}
func (n *NoOpAuthListener) OnFetchStarted()                          {}
func (n *NoOpAuthListener) OnFetchSucceeded(*JwtCredential)          {}
func (n *NoOpAuthListener) OnFetchFailed(error)                      {}
func (n *NoOpAuthListener) OnInvalidated()                           {}

var _ AuthListener = (*NoOpAuthListener)(nil)
