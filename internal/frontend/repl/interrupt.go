package repl

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// commandContext is the context the command under way runs its plans under: one
// per command, cancelled when the command ends or when Interrupt stops it. It
// raises the flag the runtime polls too, for that command or for one requested
// and waiting to begin, so an interrupt never lands between the two.
type commandContext struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	waiting int          // commands requested that have not begun
	flag    *atomic.Bool // what the runtime polls, lowered when a command ends
	halted  bool         // every command from here on begins stopped
}

// request notes a command about to wait for the session, so an interrupt that
// arrives before it begins stops it at its first step rather than vanishing.
func (c *commandContext) request() {
	c.mu.Lock()
	c.waiting++
	c.mu.Unlock()
}

// expect notes commands a host is about to make on the session's behalf, before
// any is requested, so an interrupt arriving first stops the first of them at
// its first step. The function returned withdraws the expectation, lowering a
// flag raised for a command that was never made.
func (c *commandContext) expect() func() {
	c.mu.Lock()
	c.waiting++
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.waiting--
		if c.waiting == 0 && c.cancel == nil {
			c.flag.Store(false)
		}
	}
}

// begin opens the context of a command requested; the function returned closes
// it and lowers the flag, which the next command then starts without.
func (c *commandContext) begin() func() {
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	c.waiting--
	c.ctx, c.cancel = ctx, cancel
	if c.halted {
		cancel()
		c.flag.Store(true)
	}
	c.mu.Unlock()
	return func() {
		cancel()
		c.mu.Lock()
		if c.ctx == ctx {
			c.ctx, c.cancel = nil, nil
			c.flag.Store(false)
		}
		c.mu.Unlock()
	}
}

// context is the command's context; outside a command, where nothing is
// there to interrupt, the background one.
func (c *commandContext) context() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

// scoped is a context following whichever command is under way when it is
// consulted, for a plan put from state the session keeps across commands.
func (c *commandContext) scoped() context.Context { return commandScoped{c} }

type commandScoped struct{ c *commandContext }

func (commandScoped) Deadline() (time.Time, bool) { return time.Time{}, false }
func (s commandScoped) Done() <-chan struct{}     { return s.c.context().Done() }
func (s commandScoped) Err() error                { return s.c.context().Err() }
func (commandScoped) Value(any) any               { return nil }

// interrupt cancels the command under way, or marks the one waiting to begin
// interrupted; outside a command, with nothing to stop, it does nothing.
func (c *commandContext) interrupt() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	if c.cancel != nil || c.waiting > 0 {
		c.flag.Store(true)
	}
}

// halt cancels the command under way and has every later one begin stopped.
func (c *commandContext) halt() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.halted = true
	if c.cancel != nil {
		c.cancel()
	}
	c.flag.Store(true)
}

// Halt stops the session for a process that is ending: the command under way is stopped as
// Interrupt stops it, and Halt returns holding the session once that command has ended.
func (s *Session) Halt() {
	s.command.halt()
	s.mu.Lock()
}

// Interrupt stops the command under way: the run it drives fails at its next
// step with runtime.ErrInterrupted, and a plan it put to the engines is
// cancelled. It is safe to call from another goroutine while a command runs,
// which is what it is for; the next command starts unaffected. A command
// requested but still waiting for the session is stopped at its first step.
// A command that is not running anything — a declaration being analysed, a
// file being read — ends on its own, and with no command under way or waiting
// there is nothing to stop.
func (s *Session) Interrupt() { s.command.interrupt() }

// Expecting tells the session a host is about to run commands on it, so an
// Interrupt that arrives before the first one begins stops that command at its
// first step instead of finding nothing to stop. Call the function returned
// once the commands are done.
func (s *Session) Expecting() func() { return s.command.expect() }
