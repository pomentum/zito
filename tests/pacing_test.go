package zito_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pomentum/zito"
)

// FEAT-0001 R7.
func TestTwoTextsThatDifferOnlyInMarksAndCaseAreOneQueryAndAMinusStays(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Acme - Demo (Original Mix)", "acme demo original mix"},
		{"  acme   DEMO demo ", "acme demo"},
		{"Demo -Dub", "demo -dub"},
		{"mix-dub", "mix dub"},
		{"-", ""},
		{"---  ", ""},
		{"Café Déjà", "café déjà"},
	} {
		if got := zito.Query(c.in); got != c.want {
			t.Errorf("%q gave %q, want %q", c.in, got, c.want)
		}
	}
	if !zito.Excluded("my secret phrase", []string{"Secret-Phrase"}) || zito.Excluded("my -secret phrase", []string{"secret"}) {
		t.Error("the dropped phrases were not read right")
	}
}

// fakeClock is a time that moves only when a wait ends.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	c.now = c.now.Add(d)
	n := c.now
	c.mu.Unlock()
	ch := make(chan time.Time, 1)
	ch <- n
	return ch
}

// FEAT-0001 R5.
func TestSearchesAreSpacedByTheGapAndCountedInTheWindow(t *testing.T) {
	clk := &fakeClock{now: time.Unix(1000, 0)}
	p := &zito.Pacer{Gap: 2 * time.Second, Window: time.Minute, Budget: 5, Now: clk.Now, After: clk.After}
	start := clk.Now()
	var at []time.Duration
	for i := 0; i < 11; i++ {
		if err := p.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
		at = append(at, clk.Now().Sub(start))
	}
	for i := 1; i < len(at); i++ {
		if at[i]-at[i-1] < 2*time.Second {
			t.Errorf("searches %d and %d were %v apart", i-1, i, at[i]-at[i-1])
		}
	}
	// never more than 5 in any window of a minute
	for i := range at {
		n := 0
		for j := i; j < len(at) && at[j]-at[i] < time.Minute; j++ {
			n++
		}
		if n > 5 {
			t.Errorf("%d searches in a minute from search %d", n, i)
		}
	}
}

// FEAT-0001 R5.
func TestAWaitingSearchStopsWhenItsContextEndsAndCountsNothing(t *testing.T) {
	p := &zito.Pacer{Gap: time.Hour, Budget: 1}
	if err := p.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := p.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
}

// FEAT-0001 R6.
func TestTheSameSearchAskedAgainIsGivenTheKeptAnswerAndAskedAtOnceIsRunOnce(t *testing.T) {
	var runs atomic.Int32
	var s zito.Searches[int]
	release := make(chan struct{})
	run := func(ctx context.Context) (int, error) {
		runs.Add(1)
		<-release
		return 7, nil
	}
	var wg sync.WaitGroup
	results := make(chan bool, 3)
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(q string) {
			defer wg.Done()
			v, cached, err := s.Do(context.Background(), q, run)
			if err != nil || v != 7 {
				t.Errorf("%d %v", v, err)
			}
			results <- cached
		}([]string{"Acme Demo", "acme - demo", "ACME demo!"}[i])
	}
	// wait until the two that share are waiting on the first
	for runs.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond) // the only wait that checks that nothing more ran
	close(release)
	wg.Wait()
	close(results)
	cached := 0
	for c := range results {
		if c {
			cached++
		}
	}
	if runs.Load() != 1 || cached != 2 {
		t.Errorf("ran %d times, %d of 3 shared", runs.Load(), cached)
	}
	if _, c, _ := s.Do(context.Background(), "acme demo", run); !c || runs.Load() != 1 {
		t.Error("the kept answer was not used")
	}
}

// FEAT-0001 R6.
func TestAnAnswerKeptTooLongIsSearchedAgainAndAFailureIsNotKept(t *testing.T) {
	now := time.Unix(0, 0)
	s := zito.Searches[string]{TTL: time.Minute, Max: 2, Now: func() time.Time { return now }}
	n := 0
	run := func(context.Context) (string, error) { n++; return "ok", nil }
	s.Do(context.Background(), "a", run)
	now = now.Add(2 * time.Minute)
	if _, c, _ := s.Do(context.Background(), "a", run); c || n != 2 {
		t.Errorf("cached=%v runs=%d", c, n)
	}
	bad := 0
	fail := func(context.Context) (string, error) { bad++; return "", errors.New("no") }
	s.Do(context.Background(), "b", fail)
	s.Do(context.Background(), "b", fail)
	if bad != 2 {
		t.Errorf("a failure was kept: %d runs", bad)
	}
	// at most Max answers are kept
	for _, q := range []string{"c", "d", "e", "f"} {
		s.Do(context.Background(), q, run)
		now = now.Add(time.Second)
	}
	before := n
	s.Do(context.Background(), "c", run)
	if n != before+1 {
		t.Error("the oldest answers were not dropped")
	}
}
