package protocol

import (
	"fmt"
	"slices"
)

// ErrorCode is an `area.snake_case` code sent in `error` and `message_rejected`. User-facing text for each code is
// in docs/protocol.md; a test fails if one is missing there or in the schema.
type ErrorCode string

const (
	ErrServerBusy         ErrorCode = "server.busy"
	ErrServerAICapacity   ErrorCode = "server.ai_capacity"
	ErrRateLimited        ErrorCode = "rate.limited"
	ErrProtocolInvalid    ErrorCode = "protocol.invalid"
	ErrSessionExpired     ErrorCode = "session.expired"
	ErrChatBlockedContent ErrorCode = "chat.blocked_content"
	ErrChatTooFast        ErrorCode = "chat.too_fast"
	ErrChatTooLong        ErrorCode = "chat.too_long"
	ErrChatNotEnglish     ErrorCode = "chat.not_english"
	ErrVoteTooEarly       ErrorCode = "vote.too_early"
	ErrVoteAlreadyCast    ErrorCode = "vote.already_cast"
	ErrLeaveTooEarly      ErrorCode = "leave.too_early"
	ErrReportWindowClosed ErrorCode = "report.window_closed"
	ErrAgeNotConfirmed    ErrorCode = "age.not_confirmed"
)

// errorCodes lists every code, in schema order.
//
//archcheck:allow package-state: read-only list of codes in schema order
var errorCodes = []ErrorCode{
	ErrServerBusy, ErrServerAICapacity, ErrRateLimited, ErrProtocolInvalid, ErrSessionExpired,
	ErrChatBlockedContent, ErrChatTooFast, ErrChatTooLong, ErrChatNotEnglish, ErrVoteTooEarly,
	ErrVoteAlreadyCast, ErrLeaveTooEarly, ErrReportWindowClosed, ErrAgeNotConfirmed,
}

// AllErrorCodes returns a fresh copy of every error code, in schema order.
func AllErrorCodes() []ErrorCode { return slices.Clone(errorCodes) }

// Error is what Decode returns for a frame it refuses.
//
// The transport answers with `message_rejected{clientMsgId, code}` when ClientMsgID is set (a chat message that
// parsed but broke a text rule), and with `error{code}` otherwise. Reason is for logs and tests; it never contains
// player text.
type Error struct {
	Code        ErrorCode
	ClientMsgID string
	Reason      string
}

func (e *Error) Error() string { return fmt.Sprintf("protocol: %s: %s", e.Code, e.Reason) }

func invalid(format string, args ...any) *Error {
	return &Error{Code: ErrProtocolInvalid, Reason: fmt.Sprintf(format, args...)}
}
