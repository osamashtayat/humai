package persona

import "container/list"

// Memory remembers, per player key (the salted IP hash), what the player met recently, so consecutive rounds
// don't repeat a city, vibe or activity. It is bounded: past max keys the least recently used is forgotten. It
// holds no text from the player, only the bot's own picks, and lives in RAM only.
//
// It is not safe for concurrent use: one goroutine owns it (plan §3.1). The intended owner is the matchmaker
// goroutine, which sees every AI outcome through matchmaker.Sink and starts the AI rooms (BE-05/BE-07).
type Memory struct {
	max   int
	order list.List // of uint64 keys, front = most recent
	byKey map[uint64]*memEntry
}

type memEntry struct {
	recent Recent
	elem   *list.Element
}

// NewMemory returns a memory for up to max players.
func NewMemory(max int) *Memory {
	return &Memory{max: max, byKey: make(map[uint64]*memEntry)}
}

// Recent returns what key met lately (zero if nothing).
func (m *Memory) Recent(key uint64) Recent {
	e, ok := m.byKey[key]
	if !ok {
		return Recent{}
	}
	r := e.recent
	r.Cities = append([]string(nil), r.Cities...)
	r.Vibes = append([]string(nil), r.Vibes...)
	r.Activities = append([]string(nil), r.Activities...)
	return r
}

// Remember records that key met p.
func (m *Memory) Remember(key uint64, p Profile) {
	e, ok := m.byKey[key]
	if ok {
		m.order.MoveToFront(e.elem)
	} else {
		e = &memEntry{elem: m.order.PushFront(key)}
		m.byKey[key] = e
		if m.order.Len() > m.max {
			oldest := m.order.Back()
			m.order.Remove(oldest)
			delete(m.byKey, oldest.Value.(uint64))
		}
	}
	e.recent.remember(p)
}

// Len is the number of players remembered.
func (m *Memory) Len() int {
	return len(m.byKey)
}
