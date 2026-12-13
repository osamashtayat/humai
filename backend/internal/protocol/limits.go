package protocol

// Byte limits from plan §2.1. The frontend checks the same numbers before sending.
const (
	// MaxFrameBytes is the largest inbound frame. The transport sets it as its read limit too.
	MaxFrameBytes = 1024
	// MaxTextBytes is the largest chat text, counted in UTF-8 bytes after NFC normalization.
	MaxTextBytes = 512
	// MaxIDLen is the longest clientMsgId and server id.
	MaxIDLen = 64
	// MinTokenLen and MaxTokenLen bound a resume token.
	MinTokenLen = 16
	MaxTokenLen = 128
	// MaxCombiningMarks caps consecutive combining marks (Mn/Me) to block Zalgo text.
	MaxCombiningMarks = 3
)
