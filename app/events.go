// The in-process event hub behind the standalone page's server-sent events
// (GET /api/genui/instances/{id}/events). One subscriber set per instance:
// a change to a card reaches the tabs watching THAT card and no other.
//
// The hub publishes what an action returns (a patch) and what a create
// returns (the card), so a second tab applies exactly the messages the first
// tab received. A subscriber that cannot keep up loses an event rather than
// blocking a write; the next event carries absolute values, so it re-syncs.
package main

import (
	"sync"

	"github.com/bachkukkik/mcp-genui-explore/genui"
)

// hub fans card changes out to the open streams of one instance.
type hub struct {
	mu    sync.Mutex
	subs  map[string]map[chan []byte]struct{}
	total int
}

func newHub() *hub {
	return &hub{subs: map[string]map[chan []byte]struct{}{}}
}

// subscribe adds one stream for instance. It refuses when the process already
// holds maxStreams, so one busy page cannot exhaust sockets.
func (h *hub) subscribe(instance string) (chan []byte, func(), bool) {
	if h == nil {
		return nil, nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total >= maxStreams {
		return nil, nil, false
	}
	channel := make(chan []byte, 4)
	if h.subs[instance] == nil {
		h.subs[instance] = map[chan []byte]struct{}{}
	}
	h.subs[instance][channel] = struct{}{}
	h.total++
	cancel := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		subs := h.subs[instance]
		if _, ok := subs[channel]; !ok {
			return
		}
		delete(subs, channel)
		h.total--
		close(channel)
		if len(subs) == 0 {
			delete(h.subs, instance)
		}
	}
	return channel, cancel, true
}

// publish hands one A2UI message list to every stream of instance.
func (h *hub) publish(instance string, messages []any) {
	if h == nil || instance == "" {
		return
	}
	payload, err := genui.Marshal(messages)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for channel := range h.subs[instance] {
		select {
		case channel <- payload:
		default:
		}
	}
}

// streams is the number of open streams; the test tier asserts the cap.
func (h *hub) streams() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.total
}
