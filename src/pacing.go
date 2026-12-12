package src

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Query makes a search text the way the network reads it: lower case, with every mark that is not a letter or a digit as a space, each word
// once and in the order it came. The network ignores the marks and the case, so two texts that differ only in them are one search, and
// asking for a word twice finds nothing more. A word that starts with a minus sign still excludes: "-dub" stays "-dub", and "mix-dub" is
// two words with no minus.
func Query(text string) string {
	var out []string
	seen := map[string]bool{}
	for _, tok := range strings.Fields(strings.ToLower(text)) {
		neg := len(tok) > 1 && tok[0] == '-'
		for _, w := range strings.FieldsFunc(tok, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if neg {
				w = "-" + w
			}
			if !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	return strings.Join(out, " ")
}

// Excluded says whether a query holds a phrase the server drops. The server gives its list at login; a search that holds one of its phrases
// is not sent, since it would only count against the client. A word the query excludes does not count.
func Excluded(query string, phrases []string) bool {
	var pos []string
	for _, w := range strings.Fields(Query(query)) {
		if !strings.HasPrefix(w, "-") {
			pos = append(pos, w)
		}
	}
	q := " " + strings.Join(pos, " ") + " "
	for _, p := range phrases {
		if p = Query(p); p != "" && !strings.HasPrefix(p, "-") && strings.Contains(q, " "+p+" ") {
			return true
		}
	}
	return false
}

// Pacer spaces the searches a client sends, so that however many callers ask, the network sees a person's pace. A search waits for its turn
// and is not refused: a gap between two, and a budget in a window.
//
// The network publishes no figure for what it bans, so these are the defaults of this client, chosen low, and the caller may change them.
// A user typing searches by hand sends a few a minute.
type Pacer struct {
	Gap    time.Duration // the least time between two searches, 2 s when 0
	Window time.Duration // the length of the window the budget counts in, 5 minutes when 0
	Budget int           // the most searches in a window, 40 when 0

	// Now and After are the clock and the wait, for tests.
	Now   func() time.Time
	After func(time.Duration) <-chan time.Time

	mu   sync.Mutex
	sent []time.Time
}

func (p *Pacer) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Wait returns when a search may be sent, and counts it. It returns the context's error if the context ends first, and then counts nothing.
func (p *Pacer) Wait(ctx context.Context) error {
	gap, window, budget := p.Gap, p.Window, p.Budget
	if gap <= 0 {
		gap = 2 * time.Second
	}
	if window <= 0 {
		window = 5 * time.Minute
	}
	if budget <= 0 {
		budget = 40
	}
	for {
		p.mu.Lock()
		now := p.now()
		keep := p.sent[:0]
		for _, t := range p.sent {
			if now.Sub(t) < window {
				keep = append(keep, t)
			}
		}
		p.sent = keep
		var wait time.Duration
		if n := len(p.sent); n > 0 {
			wait = gap - now.Sub(p.sent[n-1])
		}
		if len(p.sent) >= budget {
			if w := window - now.Sub(p.sent[0]); w > wait {
				wait = w
			}
		}
		if wait <= 0 {
			p.sent = append(p.sent, now)
			p.mu.Unlock()
			return nil
		}
		p.mu.Unlock()
		after := p.After
		if after == nil {
			after = time.After
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-after(wait):
		}
	}
}

// Searches keeps what a search found for a while and lets callers that ask for the same search at once share one. An answer from the
// network does not change within minutes, so a search asked again in that time costs the network nothing. A caller that joins a search under
// way waits for it, and if the caller who began it gave up, the others search again.
type Searches[T any] struct {
	// TTL is how long an answer is kept, 10 minutes when 0. Max is how many are kept, 200 when 0.
	TTL time.Duration
	Max int
	Now func() time.Time
	// Keep, if set, says whether an answer is worth keeping: an answer that holds nothing is better asked for again.
	Keep func(T) bool

	mu     sync.Mutex
	kept   map[string]kept[T]
	flying map[string]*flight[T]
}

type kept[T any] struct {
	at  time.Time
	val T
}

type flight[T any] struct {
	done chan struct{}
	val  T
	err  error
}

func (s *Searches[T]) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Do gives the answer to a query: the one kept, or the one a search already under way will give, or the one run makes. An answer that came
// with an error is not kept. The query is read as Query reads it. cached says the answer was not searched for now.
func (s *Searches[T]) Do(ctx context.Context, query string, run func(context.Context) (T, error)) (val T, cached bool, err error) {
	key := Query(query)
	ttl, max := s.TTL, s.Max
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if max <= 0 {
		max = 200
	}
	for {
		s.mu.Lock()
		if k, ok := s.kept[key]; ok && s.now().Sub(k.at) < ttl {
			s.mu.Unlock()
			return k.val, true, nil
		}
		if f, ok := s.flying[key]; ok {
			s.mu.Unlock()
			select {
			case <-f.done:
				// the caller who began this search gave up: that is theirs, not this caller's, so this one searches
				if f.err != nil && (errors.Is(f.err, context.Canceled) || errors.Is(f.err, context.DeadlineExceeded)) && ctx.Err() == nil {
					continue
				}
				return f.val, true, f.err
			case <-ctx.Done():
				return val, false, ctx.Err()
			}
		}
		if s.flying == nil {
			s.flying = map[string]*flight[T]{}
			s.kept = map[string]kept[T]{}
		}
		f := &flight[T]{done: make(chan struct{})}
		s.flying[key] = f
		s.mu.Unlock()

		s.lead(ctx, key, f, run, max)
		return f.val, false, f.err
	}
}

// lead runs a search for the caller who began it, and always ends it: the others waiting on it are let go and the entry is removed, even if run
// panics, so that a later caller for the same words is not left waiting for ever.
func (s *Searches[T]) lead(ctx context.Context, key string, f *flight[T], run func(context.Context) (T, error), max int) {
	finished := false
	defer func() {
		s.mu.Lock()
		delete(s.flying, key)
		if !finished {
			f.err = errors.New("the search ended without an answer")
		} else if f.err == nil && (s.Keep == nil || s.Keep(f.val)) {
			s.kept[key] = kept[T]{at: s.now(), val: f.val}
			if len(s.kept) > max {
				type old struct {
					k string
					t time.Time
				}
				var all []old
				for k, v := range s.kept {
					all = append(all, old{k, v.at})
				}
				sort.Slice(all, func(i, j int) bool { return all[i].t.Before(all[j].t) })
				for _, o := range all[:len(all)-max] {
					delete(s.kept, o.k)
				}
			}
		}
		s.mu.Unlock()
		close(f.done)
	}()
	f.val, f.err = run(ctx)
	finished = true
}
