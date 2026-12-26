package layers

import (
	"context"
	"sync"

	"github.com/ouroboric-dev/gungnir/schema"
)

// readsAhead is how many repositories are read, or were read, before the check comes to them. With the one that it may
// read itself, that is eight at a time.
const readsAhead = 7

// ahead reads repositories before the check comes to them. The check itself goes on alone and in its own order: only
// Source.Read runs beside it, so nothing else of the resolver needs a lock, and what the check says stays the same.
type ahead struct {
	ctx   context.Context // ends with the time of the walks
	stop  context.CancelFunc
	reads map[string]*reading // by <key>@<commit>; the check alone uses the map
	group sync.WaitGroup
}

// reading is one read. The check may look at the rest when done is closed.
type reading struct {
	done  chan struct{}
	level Level
	err   error
}

// openAhead makes it, for a check of the tree below, when the end of the walks is known.
func (c *resolver) openAhead(ctx context.Context) {
	if c.ahead == nil && c.below && c.mostAhead > 0 {
		c.ahead = &ahead{reads: map[string]*reading{}}
		c.ahead.ctx, c.ahead.stop = context.WithDeadline(ctx, c.walkEnd)
	}
}

// closeAhead ends each read that nobody came to, and waits for it: its git and its folder are gone then.
func (c *resolver) closeAhead() {
	if c.ahead != nil {
		c.ahead.stop()
		c.ahead.group.Wait()
	}
}

// start reads a repository ahead, as long as there is room. It says whether there is room for more.
func (c *resolver) start(a schema.Address, commit string) bool {
	if c.ahead == nil || len(c.ahead.reads) >= c.mostAhead {
		return false
	}
	id := key(a) + "@" + commit
	if c.ahead.reads[id] != nil {
		return true
	}
	r := &reading{done: make(chan struct{})}
	c.ahead.reads[id] = r
	c.ahead.group.Go(func() {
		defer close(r.done)
		r.level, r.err = c.source.Read(c.ahead.ctx, a, commit)
	})
	return true
}

// fetch reads a repository, or takes what was read ahead. The end of ctx is that of the walks.
func (c *resolver) fetch(ctx context.Context, a schema.Address, commit string) (Level, error) {
	id := key(a) + "@" + commit
	if c.ahead == nil || c.ahead.reads[id] == nil {
		return c.source.Read(ctx, a, commit)
	}
	r := c.ahead.reads[id]
	delete(c.ahead.reads, id)
	<-r.done
	if c.ahead.ctx.Err() != nil { // it may have ended early, which the caller sees in ctx
		<-ctx.Done()
		return Level{}, ctx.Err()
	}
	return r.level, r.err
}
