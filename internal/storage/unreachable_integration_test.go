//go:build integration

package storage_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"strconv"
	"sync"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// These tests make the driver fail as it does when the database goes away,
// and check that Unreachable knows each failure. They hold no error of the
// driver's by name: which one comes back is the driver's business.

// A forwarder stands between a pool and the database, so that a test can cut
// the connections running through it.
type forwarder struct {
	ln     net.Listener
	target string
	wg     sync.WaitGroup

	mu    sync.Mutex
	conns []net.Conn
	// The connections the pool made, which are among conns.
	clients []*net.TCPConn
	isCut   bool
}

// forward starts a forwarder to the database of pool and returns it with
// the address of a database URL that goes through it.
func forward(t *testing.T, pool *pgxpool.Pool) (*forwarder, string) {
	t.Helper()
	cfg := pool.Config().ConnConfig
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &forwarder{ln: ln, target: net.JoinHostPort(cfg.Host, strconv.Itoa(int(cfg.Port)))}
	f.wg.Go(f.accept)
	t.Cleanup(f.stop)

	u, err := url.Parse(cfg.ConnString())
	if err != nil {
		t.Fatal(err)
	}
	u.Host = ln.Addr().String()
	return f, u.String()
}

func (f *forwarder) accept() {
	for {
		down, err := f.ln.Accept()
		if err != nil {
			return
		}
		up, err := net.Dial("tcp", f.target)
		if err != nil {
			_ = down.Close()
			continue
		}
		f.mu.Lock()
		if f.isCut {
			f.mu.Unlock()
			_ = down.Close()
			_ = up.Close()
			continue
		}
		f.conns = append(f.conns, down, up)
		f.clients = append(f.clients, down.(*net.TCPConn))
		f.mu.Unlock()
		f.wg.Go(func() { _, _ = io.Copy(up, down) })
		f.wg.Go(func() { _, _ = io.Copy(down, up) })
	}
}

// cut ends every connection made so far, in order (FIN), and refuses any
// more.
func (f *forwarder) cut() {
	_ = f.ln.Close()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.isCut = true
	for _, c := range f.conns {
		_ = c.Close()
	}
	f.conns = nil
	f.clients = nil
}

// reset is cut, but the pool's connections are reset (RST): with no time to
// linger, closing a connection discards it instead of ending it in order.
func (f *forwarder) reset(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	for _, c := range f.clients {
		if err := c.SetLinger(0); err != nil {
			f.mu.Unlock()
			t.Fatal(err)
		}
	}
	f.mu.Unlock()
	f.cut()
}

func (f *forwarder) stop() {
	f.cut()
	f.wg.Wait()
}

// The ways a connection is lost. Each names what the pool's socket meets, so
// that a test can tell it lost the connection in the way it says.
var losses = []struct {
	name  string
	lose  func(*testing.T, *forwarder)
	meets error
}{
	{"closed", func(_ *testing.T, f *forwarder) { f.cut() }, io.EOF},
	{"reset", func(t *testing.T, f *forwarder) { f.reset(t) }, syscall.ECONNRESET},
}

// A socketRecord holds the first error met by a pool's sockets.
type socketRecord struct {
	mu    sync.Mutex
	first error
}

func (r *socketRecord) note(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first == nil {
		r.first = err
	}
}

func (r *socketRecord) met() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.first
}

type recordedConn struct {
	net.Conn
	record *socketRecord
}

func (c recordedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if err != nil {
		c.record.note(err)
	}
	return n, err
}

func (c recordedConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	if err != nil {
		c.record.note(err)
	}
	return n, err
}

// recordedPool is a pool on databaseURL whose sockets are recorded.
func recordedPool(t *testing.T, databaseURL string) (*pgxpool.Pool, *socketRecord) {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	record := &socketRecord{}
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return recordedConn{c, record}, nil
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return pool, record
}

func TestADatabaseThatRefusesConnectionsIsUnreachable(t *testing.T) {
	// Nothing listens at port 1.
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/nothing")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	_, err = pool.Begin(t.Context())
	if err == nil {
		t.Fatal("a transaction began on a database that refuses connections")
	}
	if !storage.Unreachable(err) {
		t.Errorf("Unreachable = false for %v", err)
	}
}

func TestAConnectionCutInATransactionIsUnreachable(t *testing.T) {
	for _, loss := range losses {
		t.Run(loss.name, func(t *testing.T) {
			f, databaseURL := forward(t, testdb.New(t))
			pool, record := recordedPool(t, databaseURL)
			defer pool.Close()
			tx, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			// The connection is gone, so this has nothing to undo.
			defer func() { _ = tx.Rollback(context.Background()) }()

			loss.lose(t, f)

			// Every later step of the transaction must be known, not only
			// the first: a caller may report whichever it met.
			_, err = tx.Exec(t.Context(), "SELECT 1")
			if err == nil {
				t.Fatal("a statement ran on a cut connection")
			}
			if !errors.Is(record.met(), loss.meets) {
				t.Fatalf("the socket met %v, want %v", record.met(), loss.meets)
			}
			if !storage.Unreachable(err) {
				t.Errorf("the statement: Unreachable = false for %v", err)
			}
			if err := tx.Commit(t.Context()); err == nil || !storage.Unreachable(err) {
				t.Errorf("the commit: Unreachable = false for %v", err)
			}
		})
	}
}

// waitForLock begins a transaction on pool and, in it, a statement that
// waits for a lock held until the test ends. It returns once the server
// reports the statement waiting, so the driver is certain to be reading;
// the channel then gives the error the statement ends with. direct is a
// second pool on the same database.
func waitForLock(ctx context.Context, t *testing.T, direct, pool *pgxpool.Pool) <-chan error {
	t.Helper()
	holder, err := direct.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	if _, err := holder.Exec(t.Context(), "SELECT pg_advisory_xact_lock(1)"); err != nil {
		t.Fatal(err)
	}

	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The connection is gone by the end of each test, so this has nothing
	// to undo.
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	pid := tx.Conn().PgConn().PID()
	ended := make(chan error, 1)
	go func() {
		_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1)")
		ended <- err
	}()

	for waiting := false; !waiting; {
		select {
		case err := <-ended:
			t.Fatalf("the statement ended before it waited: %v", err)
		default:
		}
		err := direct.QueryRow(t.Context(),
			"SELECT EXISTS (SELECT FROM pg_stat_activity WHERE pid = $1 AND wait_event_type = 'Lock')",
			int32(pid)).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
	}
	return ended
}

// The driver is waiting for the answer when the connection goes, so it
// meets the loss while reading, not while writing.
func TestAConnectionCutDuringAStatementIsUnreachable(t *testing.T) {
	for _, loss := range losses {
		t.Run(loss.name, func(t *testing.T) {
			direct := testdb.New(t)
			f, databaseURL := forward(t, direct)
			pool, record := recordedPool(t, databaseURL)
			// Closed after the transaction waitForLock begins has been given
			// up.
			t.Cleanup(pool.Close)
			ended := waitForLock(t.Context(), t, direct, pool)

			loss.lose(t, f)

			err := <-ended
			if err == nil {
				t.Fatal("a statement ran to its end on a cut connection")
			}
			if !errors.Is(record.met(), loss.meets) {
				t.Fatalf("the socket met %v, want %v", record.met(), loss.meets)
			}
			if !storage.Unreachable(err) {
				t.Errorf("Unreachable = false for %v", err)
			}
		})
	}
}

// The driver gives up a statement whose context ends, and closes the
// connection to do it. That is the caller's limit, not a lost database.
func TestAStatementEndedByItsContextIsNotUnreachable(t *testing.T) {
	direct := testdb.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// A second pool on the same database: the lock is the database's own.
	pool, err := pgxpool.NewWithConfig(t.Context(), direct.Config())
	if err != nil {
		t.Fatal(err)
	}
	// Closed after the transaction waitForLock begins has been given up.
	t.Cleanup(pool.Close)
	ended := waitForLock(ctx, t, direct, pool)

	cancel()

	err = <-ended
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the context's error", err)
	}
	if storage.Unreachable(err) {
		t.Errorf("Unreachable = true for %v", err)
	}
}

// The context ends an attempt to connect, on a pool that holds no
// connection yet.
func TestAConnectionAttemptEndedByItsContextIsNotUnreachable(t *testing.T) {
	_, databaseURL := forward(t, testdb.New(t))
	pool, err := pgxpool.New(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = pool.Begin(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the context's error", err)
	}
	if storage.Unreachable(err) {
		t.Errorf("Unreachable = true for %v", err)
	}
}

func TestASessionTheServerEndedIsUnreachable(t *testing.T) {
	pool := testdb.New(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	// A second connection ends the first one's session, as the server does
	// to every session when it shuts down. The call returns once it has.
	pid := tx.Conn().PgConn().PID()
	var ended bool
	err = pool.QueryRow(t.Context(), "SELECT pg_terminate_backend($1, 10000)", int32(pid)).Scan(&ended)
	if err != nil || !ended {
		t.Fatalf("ending the session: ended = %v, err = %v", ended, err)
	}

	_, err = tx.Exec(t.Context(), "SELECT 1")
	if err == nil {
		t.Fatal("a statement ran in a session the server ended")
	}
	if !storage.Unreachable(err) {
		t.Errorf("Unreachable = false for %v", err)
	}
}

func TestAStatementTheDatabaseRefusesIsNotUnreachable(t *testing.T) {
	_, err := testdb.Tx(t).Exec(t.Context(), "SELECT 1/0")
	if err == nil {
		t.Fatal("dividing by zero succeeded")
	}
	if storage.Unreachable(err) {
		t.Errorf("Unreachable = true for %v", err)
	}
}

func TestAnEndedContextIsNotUnreachable(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := testdb.New(t).Exec(ctx, "SELECT 1")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the context's error", err)
	}
	if storage.Unreachable(err) {
		t.Errorf("Unreachable = true for %v", err)
	}
}
