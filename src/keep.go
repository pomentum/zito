package src

import (
	"context"
	"errors"
	"time"
)

// stableAfter is how long a session must have lasted for Keep to start its waits over.
const stableAfter = time.Minute

// Keep opens a session and opens another each time it ends, until the context ends. open is called with each new session, in this goroutine,
// and must not block: it starts what the program does with the session. Between two sessions Keep waits Config.RetryMin, then twice that,
// up to Config.RetryMax, and starts again at RetryMin after a session that lasted a minute.
//
// Keep stops, and says why, when the context ends (its error), when the server refuses the login (an ErrLogin), when the account logged in
// somewhere else (ErrRelogged: a client that logs in again would put the other one out, and be put out in turn), and when the program closes
// the session itself (nil). It does not stop for a server that cannot be reached: that is what the waits are for.
func Keep(ctx context.Context, cfg Config, open func(*Session)) error {
	lo, hi := cfg.RetryMin, cfg.RetryMax
	if lo <= 0 {
		lo = 5 * time.Second
	}
	if hi <= 0 {
		hi = 5 * time.Minute
	}
	hi = max(hi, lo)
	wait := lo
	for {
		began := time.Now()
		s, err := Open(ctx, cfg)
		if err == nil {
			open(s)
			select {
			case <-s.Done():
			case <-ctx.Done():
				s.Close()
				return ctx.Err()
			}
			switch err = s.Err(); {
			case err == nil:
				return nil // the program closed it
			case errors.Is(err, ErrRelogged):
				return err
			}
		}
		var refused ErrLogin
		if errors.As(err, &refused) {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(began) >= stableAfter {
			wait = lo
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
		wait = min(wait*2, hi)
	}
}
