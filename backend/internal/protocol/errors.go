package protocol

import (
	"errors"
	"fmt"
)

// ErrorCode is an `area.snake_case` code sent in `error` and `message_rejected` events.
type ErrorCode string

// Error codes. Keep in sync with $defs.ErrorCode in the schema and the table in docs/protocol.md (tests check both).
const (
	ErrServerBusy         ErrorCode = "server.busy"
	ErrServerAICapacity   ErrorCode = "server.ai_capacity"
	ErrRateLimited        ErrorCode = "rate.limited"
	ErrProtocolInvalid    ErrorCode = "protocol.invalid"
	ErrSessionExpired     ErrorCode = "session.expired"
	ErrChatBlockedContent ErrorCode = "chat.blocked_content"
	ErrChatTooFast        ErrorCode = "chat.too_fast"
	ErrChatTooLong        ErrorCode = "chat.too_long"
	ErrVoteTooEarly       ErrorCode = "vote.too_early"
	ErrVoteAlreadyCast    ErrorCode = "vote.already_cast"
	ErrReportWindowClosed ErrorCode = "report.window_closed"
	ErrAgeNotConfirmed    ErrorCode = "age.not_confirmed"
)

// AllErrorCodes returns every error code, in schema order.
func AllErrorCodes() []ErrorCode {
	return []ErrorCode{
		ErrServerBusy, ErrServerAICapacity, ErrRateLimited, ErrProtocolInvalid, ErrSessionExpired,
		ErrChatBlockedContent, ErrChatTooFast, ErrChatTooLong, ErrVoteTooEarly, ErrVoteAlreadyCast,
		ErrReportWindowClosed, ErrAgeNotConfirmed,
	}
}

// Sentinels for the ways Decode can fail. They are wrapped in an *Error, so callers can use errors.Is for the
// cause and errors.As for the code to send back.
var (
	ErrFrameTooLarge = errors.New("frame too large")
	ErrMalformed     = errors.New("malformed frame")
	ErrUnknownType   = errors.New("unknown event type")
	ErrInvalidField  = errors.New("invalid field")
	ErrTextTooLong   = errors.New("text too long")
	ErrNotAdult      = errors.New("age not confirmed")
)

// Error is a decode failure with the code the client should receive. The message never contains player text.
type Error struct {
	Code ErrorCode
	err  error
}

func (e *Error) Error() string { return fmt.Sprintf("protocol: %s: %v", e.Code, e.err) }
func (e *Error) Unwrap() error { return e.err }

func newError(code ErrorCode, sentinel error, detail string) *Error {
	if detail == "" {
		return &Error{Code: code, err: sentinel}
	}
	return &Error{Code: code, err: fmt.Errorf("%w: %s", sentinel, detail)}
}
