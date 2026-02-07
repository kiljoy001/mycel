package history

import (
	"net/url"
	"strings"
)

type History struct {
	items   []Item
	current int
}

func (h History) URL() *url.URL {
	if len(h.items) == 0 {
		return nil
	}
	return h.items[h.current].URL
}

func (h *History) Push(u *url.URL, oldScroll int) {
	// If not at the end, truncate forward history
	if len(h.items) > 0 {
		// Update scroll position of the current page before leaving
		h.setScroll(oldScroll)

		// Don't push duplicate of current
		if h.items[h.current].URL.String() == u.String() {
			return
		}

		// Truncate history after current
		h.items = h.items[:h.current+1]
	}

	it := Item{u, 0}
	h.items = append(h.items, it)
	h.current = len(h.items) - 1
}

func (h *History) Back() {
	if h.current > 0 {
		h.current--
	}
}

func (h *History) Forward() {
	if h.current < len(h.items)-1 {
		h.current++
	}
}

func (h *History) String() string {
	addrs := make([]string, len(h.items))
	for i, it := range h.items {
		prefix := "  "
		if i == h.current {
			prefix = "* "
		}
		addrs[i] = prefix + it.URL.String()
	}
	return strings.Join(addrs, "\n")
}

func (h *History) Scroll() int {
	if len(h.items) == 0 {
		return 0
	}
	return h.items[h.current].Scroll
}

func (h *History) setScroll(s int) {
	if len(h.items) > 0 {
		h.items[h.current].Scroll = s
	}
}

type Item struct {
	*url.URL
	Scroll int
}
