package sessiontools

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/toolkit"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// Factory makes a fresh REPL session, configured as the command starting the
// server configures one.
type Factory func() (*repl.Session, error)

// DefaultSession is the session a tool uses when the call names none.
const DefaultSession = "default"

// Default session bounds: how many open REPL sessions one owner and the server
// may hold at once, and how long an unused session stays open before it is reaped.
const (
	DefaultMaxSessionsPerOwner = 16
	DefaultMaxSessions         = 128
	DefaultSessionIdleTimeout  = 30 * time.Minute
	maxExpiredDefaults         = 1024
)

// ErrTooManySessions reports an open refused because the owner's or server's
// session bound is reached.
var ErrTooManySessions = errors.New("session limit reached")

// ErrSessionExpired reports a default session reaped for inactivity before its next call.
var ErrSessionExpired = errors.New("session expired")

// Manager holds the sessions by owner and name, an owner's default made on first
// use; a session answers one call at a time, and a call whose context ends interrupts it.
type Manager struct {
	root            toolkit.Root
	factory         Factory
	mu              sync.Mutex
	sessions        map[Key]*held
	expiredDefaults map[string]int64
	maxPerOwner     int
	maxTotal        int
	idleTimeout     time.Duration
	now             func() time.Time
}

// Key names a session: the principal that owns it (guard.Principal.ID) and
// the name it gave, so two principals' sessions of one name never meet.
type Key struct {
	Owner, Name string
}

// held is one open session and the turn serializing its calls, a one-slot channel so a wait
// for it can end with the context; closed is set holding the turn and read without it.
type held struct {
	key      Key
	turn     chan struct{}
	sess     *repl.Session
	closed   atomic.Bool
	lastUsed atomic.Int64
	active   atomic.Int32
}

func newHeld(key Key, sess *repl.Session) *held {
	return &held{key: key, turn: make(chan struct{}, 1), sess: sess}
}

// take waits for the session's turn and returns what gives it back, or the
// error of a ctx that ended first.
func (h *held) take(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case h.turn <- struct{}{}:
		// Both may be ready at once: a ctx that ended does not keep the turn.
		if err := ctx.Err(); err != nil {
			<-h.turn
			return nil, err
		}
		return func() { <-h.turn }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// NewManager returns a manager with no sessions open; root is the workspace
// folder, which must exist, that tool paths resolve against and stay under.
func NewManager(root string, factory Factory) (*Manager, error) {
	r, err := toolkit.NewRoot(root)
	if err != nil {
		return nil, err
	}
	return &Manager{
		root:            r,
		factory:         factory,
		sessions:        map[Key]*held{},
		expiredDefaults: map[string]int64{},
		maxPerOwner:     DefaultMaxSessionsPerOwner,
		maxTotal:        DefaultMaxSessions,
		idleTimeout:     DefaultSessionIdleTimeout,
		now:             time.Now,
	}, nil
}

// SetLimits adjusts the per-owner and server-wide open session caps and idle
// expiry; a non-positive value leaves that bound unchecked.
func (m *Manager) SetLimits(maxPerOwner, maxTotal int, idleTimeout time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.maxPerOwner = maxPerOwner
	m.maxTotal = maxTotal
	m.idleTimeout = idleTimeout
}

// reapIdle closes any idle session past idleTimeout that has no call using or
// waiting on it.
func (m *Manager) reapIdle() {
	m.mu.Lock()
	timeout := m.idleTimeout
	if timeout <= 0 || len(m.sessions) == 0 {
		m.mu.Unlock()
		return
	}
	nowNano := m.now().UnixNano()
	cutoff := nowNano - int64(timeout)
	var stale []*held
	for key, h := range m.sessions {
		if h.active.Load() == 0 && h.lastUsed.Load() <= cutoff {
			delete(m.sessions, key)
			if key.Name == DefaultSession {
				m.recordExpiredDefaultLocked(key.Owner, nowNano)
			}
			stale = append(stale, h)
		}
	}
	m.mu.Unlock()
	for _, h := range stale {
		h.close()
	}
}

func (m *Manager) recordExpiredDefaultLocked(owner string, nowNano int64) {
	m.expiredDefaults[owner] = nowNano
	if len(m.expiredDefaults) <= maxExpiredDefaults {
		return
	}
	var oldestOwner string
	var oldest int64
	first := true
	for k, ts := range m.expiredDefaults {
		if first || ts < oldest {
			oldestOwner, oldest, first = k, ts, false
		}
	}
	delete(m.expiredDefaults, oldestOwner)
}

// ForgetExpired drops any default-session expiry marker held for owner.
func (m *Manager) ForgetExpired(owner string) {
	m.mu.Lock()
	delete(m.expiredDefaults, owner)
	m.mu.Unlock()
}

func (m *Manager) checkLimitsLocked(owner string) error {
	if m.maxPerOwner > 0 {
		owned := 0
		for key := range m.sessions {
			if key.Owner == owner {
				owned++
			}
		}
		if owned >= m.maxPerOwner {
			return fmt.Errorf("%w: owner already has %d open sessions (limit %d); close one with session_close", ErrTooManySessions, owned, m.maxPerOwner)
		}
	}
	if m.maxTotal > 0 && len(m.sessions) >= m.maxTotal {
		return fmt.Errorf("%w: server already has %d open sessions (limit %d)", ErrTooManySessions, len(m.sessions), m.maxTotal)
	}
	return nil
}

func (h *held) close() {
	h.sess.Interrupt()
	h.turn <- struct{}{}
	defer func() { <-h.turn }()
	if h.closed.Swap(true) {
		return
	}
	h.sess.Clear()
}

// ErrNoSession reports a name no open session of the owner has.
var ErrNoSession = errors.New("no such session")

// Open makes owner's session under name; an empty name is the default
// session. It fails if owner has that name open.
func (m *Manager) Open(owner, name string) (string, error) {
	return m.OpenIn(owner, name, "")
}

// OpenIn is Open with the directory the session looks its unresolved root
// namespaces for under: a directory under the workspace root, which the
// session loads files from on demand; empty looks nowhere.
func (m *Manager) OpenIn(owner, name, root string) (string, error) {
	if name == "" {
		name = DefaultSession
	}
	if root != "" {
		resolved, err := m.Resolve(root)
		if err != nil {
			return name, err
		}
		root = resolved
	}
	m.reapIdle()
	key := Key{Owner: owner, Name: name}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.sessions[key]; taken {
		return name, fmt.Errorf("session %q is already open", name)
	}
	if err := m.checkLimitsLocked(owner); err != nil {
		return name, err
	}
	sess, err := m.factory()
	if err != nil {
		return name, err
	}
	m.confine(sess)
	if err := sess.SetWorkspaceRoot(root); err != nil {
		return name, err
	}
	h := newHeld(key, sess)
	h.lastUsed.Store(m.now().UnixNano())
	m.sessions[key] = h
	if name == DefaultSession {
		delete(m.expiredDefaults, owner)
	}
	return name, nil
}

// Get returns owner's session called name, the default opened on first use, any
// other opened and not closed since; it does not wait for the session's calls, as Use does.
func (m *Manager) Get(owner, name string) (*repl.Session, error) {
	h, err := m.get(owner, name, false)
	if err != nil {
		return nil, err
	}
	if h.closed.Load() {
		return nil, h.closedErr()
	}
	return h.sess, nil
}

// closedErr reports a session closed while a call waited for it.
func (h *held) closedErr() error {
	return fmt.Errorf("%w: %q was closed while the call waited for it", ErrNoSession, h.key.Name)
}

func (m *Manager) get(owner, name string, holdActive bool) (*held, error) {
	m.reapIdle()
	if name == "" {
		name = DefaultSession
	}
	key := Key{Owner: owner, Name: name}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now().UnixNano()
	if h, ok := m.sessions[key]; ok {
		h.lastUsed.Store(now)
		if holdActive {
			h.active.Add(1)
		}
		return h, nil
	}
	if name != DefaultSession {
		return nil, fmt.Errorf("%w: %q (session_list names the open ones; session_open opens another)", ErrNoSession, name)
	}
	if _, expired := m.expiredDefaults[owner]; expired {
		return nil, fmt.Errorf("%w (%w): %q expired after inactivity; open a new session with session_open", ErrSessionExpired, ErrNoSession, DefaultSession)
	}
	if err := m.checkLimitsLocked(owner); err != nil {
		return nil, err
	}
	sess, err := m.factory()
	if err != nil {
		return nil, err
	}
	m.confine(sess)
	h := newHeld(key, sess)
	h.lastUsed.Store(now)
	if holdActive {
		h.active.Add(1)
	}
	m.sessions[key] = h
	return h, nil
}

// Use runs fn on owner's session called name after any call running on it, a session closed
// meanwhile being ErrNoSession; a ctx that ends stops the wait or interrupts the command under way.
func (m *Manager) Use(ctx context.Context, owner, name string, fn func(*repl.Session) error) error {
	h, err := m.get(owner, name, true)
	if err != nil {
		return err
	}
	defer h.active.Add(-1)
	release, err := h.take(ctx)
	if err != nil {
		return err
	}
	defer release()
	defer func() { h.lastUsed.Store(m.now().UnixNano()) }()
	if h.closed.Load() {
		return h.closedErr()
	}
	// Expected before the callback is armed, so a cancellation that lands
	// before fn's first command begins still stops that command.
	defer h.sess.Expecting()()
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(interrupted)
		h.sess.Interrupt()
	})
	err = fn(h.sess)
	// A callback already under way finishes before the lock is released, or it
	// would interrupt the next call's command.
	if !stop() {
		<-interrupted
	}
	return err
}

// Close ends owner's session called name, interrupting its command first; a
// call still waiting for the session fails rather than running on the cleared one.
func (m *Manager) Close(owner, name string) error {
	if name == "" {
		name = DefaultSession
	}
	key := Key{Owner: owner, Name: name}
	m.mu.Lock()
	h, ok := m.sessions[key]
	if ok {
		delete(m.sessions, key)
		if name == DefaultSession {
			delete(m.expiredDefaults, owner)
		}
	}
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: %q", ErrNoSession, name)
	}
	h.close()
	return nil
}

// Names lists owner's open sessions, sorted.
func (m *Manager) Names(owner string) []string {
	m.reapIdle()
	m.mu.Lock()
	defer m.mu.Unlock()
	names := make([]string, 0, len(m.sessions))
	for key := range m.sessions {
		if key.Owner == owner {
			names = append(names, key.Name)
		}
	}
	sort.Strings(names)
	return names
}

// Keys lists every open session of every owner, sorted by owner then name;
// what sysml:admin sees.
func (m *Manager) Keys() []Key {
	m.reapIdle()
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]Key, 0, len(m.sessions))
	for key := range m.sessions {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Owner != keys[j].Owner {
			return keys[i].Owner < keys[j].Owner
		}
		return keys[i].Name < keys[j].Name
	})
	return keys
}

// CloseAll ends every session of every owner, as the server does on exit.
func (m *Manager) CloseAll() {
	for _, key := range m.Keys() {
		_ = m.Close(key.Owner, key.Name)
	}
	m.mu.Lock()
	clear(m.expiredDefaults)
	m.mu.Unlock()
}

// Resolve makes a path absolute against the workspace root and refuses one
// that leaves it: a tool's paths may be relative, absolute or under the
// user's home (`~`, expanded), but the file touched must lie under the root,
// as spelled and once the symlinks on the way to it are followed, so a client
// cannot read or write beyond the workspace it was given. Standard input is
// no file a tool can read, so a lone "-" is refused.
func (m *Manager) Resolve(path string) (string, error) {
	path = strings.TrimSpace(path)
	switch {
	case path == "":
		return "", errors.New("a path is required")
	case path == "-":
		return "", errors.New("standard input is not available to a tool; name a file")
	}
	res, err := m.root.Resolve(repl.ExpandHome(path))
	if err != nil {
		return "", err
	}
	return res.Path, nil
}

// confine keeps every file sess reads or writes under the workspace root: its
// paths are checked by Guard, its saves are written through WriteFile, and its
// check/SMT witnesses are written through WriteWitness.
func (m *Manager) confine(sess *repl.Session) {
	sess.SetFileGuard(m.Guard)
	sess.SetFileWriter(m.WriteFile)
	sess.SetWitnessWriter(m.WriteWitness)
}

// WriteWitness writes a check or SMT witness file through the workspace root's
// os.Root handle, creating missing subdirectories inside the root and refusing
// any symlink repointed outside it.
func (m *Manager) WriteWitness(path, text string) error {
	if !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return fmt.Errorf("resolving %s: %w", path, err)
		}
		path = abs
	}
	return m.root.WriteFileCreateDir(path, []byte(text))
}

// WriteFile writes a file a session saves through the workspace root, so the
// bytes land where the root's directory handle says, not where a path resolved
// again at write time leads: a link repointed out of the root after Guard
// passed it is refused. A relative path is taken from the working directory.
func (m *Manager) WriteFile(path string, content []byte) (replaced bool, err error) {
	if !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return false, fmt.Errorf("resolving %s: %w", path, err)
		}
		path = abs
	}
	return m.root.WriteFile(path, content)
}

// Guard is the check every file a session reads or writes must pass, however
// it was named — by a typed tool, by a %load or %save through repl_command, or
// found by walking a directory or following a dependency: the file must lie
// under the workspace root as spelled and once its symlinks are followed, or
// really under one of the exempt directories (the library roots, for a load).
// A relative path is taken from the working directory, as the prompt takes it.
func (m *Manager) Guard(path string, exempt []string) error {
	spelled := path
	if !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return fmt.Errorf("resolving %s: %w", path, err)
		}
		path = abs
	}
	if _, err := m.root.Resolve(path, toolkit.Exempt(exempt...)); err != nil {
		return err
	}
	if !slices.Contains(strings.Split(filepath.ToSlash(spelled), "/"), "..") {
		return nil
	}
	// Resolve judged the path cleaned, while the session opens it as spelled: a
	// `..` after a link leaves the link's target, so the file opened is judged too.
	// Nothing else cleaning removes changes the file a path names.
	return m.root.OpensUnder(spelled, exempt)
}
