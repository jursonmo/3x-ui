// Package deviceseat arbitrates authenticated streams for single-device accounts.
package deviceseat

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

type Source struct {
	Device string
	IP     netip.Addr
}

type Takeover struct {
	Old, New Source
	Closed   int
}

var ErrReplaced = errors.New("source was replaced while this seat is occupied")

const grace = 15 * time.Second

type stream struct{ conn io.Closer }

type seat struct {
	current         Source
	streams         map[*stream]struct{}
	replacedDevices map[string]bool
	replaced        map[Source]bool
	idleUntil       time.Time
}

type Registry struct {
	mu       sync.Mutex
	accounts map[string]*seat
	now      func() time.Time
}

func (r *Registry) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// Connect accepts a stream only after protocol authentication succeeds.
// The caller releases its registration when forwarding ends.
func (r *Registry) Connect(account string, src Source, conn io.Closer) (func(), *Takeover, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	src.IP = src.IP.Unmap()
	s := r.accounts[account]
	if s != nil && !s.idleUntil.IsZero() && !r.clock().Before(s.idleUntil) {
		delete(r.accounts, account)
		s = nil
	}
	if s != nil && (s.replaced[src] || s.replacedDevices[src.Device]) {
		return nil, nil, ErrReplaced
	}
	if account == "" || src.Device == "" || !src.IP.IsValid() || conn == nil {
		return nil, nil, errors.New("authenticated account, device, source IP and stream required")
	}
	if s == nil {
		if r.accounts == nil {
			r.accounts = make(map[string]*seat)
		}
		s = &seat{current: src, streams: make(map[*stream]struct{}), replacedDevices: make(map[string]bool), replaced: make(map[Source]bool)}
		r.accounts[account] = s
	}
	var event *Takeover
	if s.current != src {
		event = &Takeover{Old: s.current, New: src}
		for old := range s.streams {
			if err := old.conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.ErrClosedPipe) {
				return nil, nil, err
			}
			delete(s.streams, old)
			event.Closed++
		}
		if s.current.Device != src.Device {
			s.replacedDevices[s.current.Device] = true
		}
		s.replaced[s.current] = true
		s.current = src
	}
	st := &stream{conn: conn}
	s.streams[st] = struct{}{}
	s.idleUntil = time.Time{}
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, present := s.streams[st]; !present {
			return
		}
		delete(s.streams, st)
		if len(s.streams) == 0 {
			deadline := r.clock().Add(grace)
			s.idleUntil = deadline
			time.AfterFunc(grace, func() {
				r.mu.Lock()
				defer r.mu.Unlock()
				if r.accounts[account] == s && s.idleUntil.Equal(deadline) {
					delete(r.accounts, account)
				}
			})
		}
	}, event, nil
}

type Credential struct {
	Account, Device, Credential string
	ClientID, HwidID            int
}

type Store interface {
	Devices(context.Context) ([]Credential, error)
	Record(context.Context, string, Takeover) error
}
