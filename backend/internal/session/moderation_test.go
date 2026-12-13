package session

import (
	"testing"
	"testing/synctest"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// A seat may send the same line twice in a row; the third copy is refused as spam and never relayed (BE-16).
func TestRepeatedMessageRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		say(t, a, b, "c1", "hello")
		say(t, a, b, "c2", "  HELLO ")
		a.do(protocol.ChatMessage{ClientMsgID: "c3", Text: "hello"})
		synctest.Wait()
		if r := only[protocol.MessageRejected](t, a.take()); r.Code != protocol.ErrChatBlockedContent {
			t.Fatalf("rejected %+v", r)
		}
		if evs := b.take(); len(evs) != 0 {
			t.Fatalf("partner got %v", types(evs))
		}
		say(t, a, b, "c4", "something else")
		say(t, a, b, "c5", "hello") // not in a row any more
		a.cancel()
		b.cancel()
		synctest.Wait()
		finish(t, l)
	})
}
