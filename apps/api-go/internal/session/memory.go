package session

import (
	"container/list"
	"context"
	"sync"
	"time"
)

// How many sessions the memory store keeps before dropping the one least
// recently used.
const memoryCapacity = 5_000

// Memory keeps sessions in this process. The default, and correct whenever
// there is one API process.
//
// Losing a session on restart costs a re-submit, which is a fair price for
// having no infrastructure at all. It stops being fair the moment there are
// two instances: the card request lands in a process that never saw the
// proposal, and the gate returns session_not_found.
type Memory struct {
	mu       sync.Mutex
	capacity int
	now      func() time.Time
	// Most recently used at the front.
	order   *list.List
	entries map[string]*list.Element
}

type memoryEntry struct {
	proposal  *Proposal
	expiresAt time.Time
}

// NewMemory makes an empty store.
func NewMemory() *Memory {
	return &Memory{
		capacity: memoryCapacity,
		now:      time.Now,
		order:    list.New(),
		entries:  map[string]*list.Element{},
	}
}

func (m *Memory) Create(_ context.Context, option string, sentences []Sentence) (*Proposal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	proposal := build(option, sentences, now)
	m.entries[proposal.ID] = m.order.PushFront(&memoryEntry{proposal, now.Add(TTL)})

	for m.order.Len() > m.capacity {
		m.remove(m.order.Back())
	}
	return proposal, nil
}

func (m *Memory) Get(_ context.Context, id string) (*Proposal, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	element, ok := m.entries[id]
	if !ok {
		return nil, false, nil
	}
	entry := element.Value.(*memoryEntry)
	if !entry.expiresAt.After(m.now()) {
		m.remove(element)
		return nil, false, nil
	}
	m.order.MoveToFront(element)
	return entry.proposal, true, nil
}

func (m *Memory) remove(element *list.Element) {
	m.order.Remove(element)
	delete(m.entries, element.Value.(*memoryEntry).proposal.ID)
}
