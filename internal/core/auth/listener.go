package auth

import (
	"errors"
	"net"
	"sync"
)

// multiListener accepts on two listeners (IPv4 and IPv6 loopback), because
// "localhost" in the redirect URI may resolve to either.
type multiListener struct {
	primary, extra net.Listener
	once           sync.Once
	conns          chan net.Conn
	errs           chan error
	closed         chan struct{}
}

func (m *multiListener) start() {
	m.conns, m.errs, m.closed = make(chan net.Conn), make(chan error, 2), make(chan struct{})
	for _, l := range []net.Listener{m.primary, m.extra} {
		go func(l net.Listener) {
			for {
				c, err := l.Accept()
				if err != nil {
					select {
					case m.errs <- err:
					case <-m.closed:
					}
					return
				}
				select {
				case m.conns <- c:
				case <-m.closed:
					_ = c.Close()
					return
				}
			}
		}(l)
	}
}

func (m *multiListener) Accept() (net.Conn, error) {
	m.once.Do(m.start)
	select {
	case c := <-m.conns:
		return c, nil
	case err := <-m.errs:
		return nil, err
	case <-m.closed:
		return nil, net.ErrClosed
	}
}

func (m *multiListener) Close() error {
	m.once.Do(m.start)
	select {
	case <-m.closed:
		return nil
	default:
		close(m.closed)
	}
	return errors.Join(m.primary.Close(), m.extra.Close())
}

func (m *multiListener) Addr() net.Addr { return m.primary.Addr() }
