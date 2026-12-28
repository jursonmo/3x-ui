package deviceseat

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestNewDeviceAtSameIPClosesOnlyOriginalAccountStreams(t *testing.T) {
	var r Registry
	phone := Source{"phone", netip.MustParseAddr("192.0.2.1")}
	laptop := Source{"laptop", phone.IP}
	open := func(account string, source Source) (net.Conn, func()) {
		local, remote := net.Pipe()
		t.Cleanup(func() { local.Close(); remote.Close() })
		release, _, err := r.Connect(account, source, local)
		if err != nil {
			t.Fatal(err)
		}
		return remote, release
	}
	first, release := open("one", phone)
	second, _ := open("one", phone)
	other, _ := open("two", phone)
	active, _ := open("one", laptop)
	release()
	for _, stream := range []net.Conn{first, second} {
		if err := stream.SetReadDeadline(time.Now()); !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("old stream remains open: %v", err)
		}
	}
	_, _, err := r.Connect("one", phone, nil)
	if !errors.Is(err, ErrReplaced) {
		t.Fatalf("old device reconnect: %v", err)
	}
	for _, stream := range []net.Conn{other, active} {
		if err := stream.SetReadDeadline(time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSourceIPChangeAndGracePeriod(t *testing.T) {
	now := time.Now()
	r := Registry{now: func() time.Time { return now }}
	a := Source{"phone", netip.MustParseAddr("192.0.2.1")}
	b := Source{"phone", netip.MustParseAddr("192.0.2.2")}
	c1, p1 := net.Pipe()
	defer p1.Close()
	c2, p2 := net.Pipe()
	defer p2.Close()
	defer c2.Close()
	releaseOld, _, err := r.Connect("one", a, c1)
	if err != nil {
		t.Fatal(err)
	}
	releaseNew, event, err := r.Connect("one", b, c2)
	if err != nil || event == nil || event.Old != a || event.New != b || event.Closed != 1 {
		t.Fatalf("event = %+v, err = %v", event, err)
	}
	releaseOld()
	releaseNew()
	if _, _, err := r.Connect("one", a, nil); !errors.Is(err, ErrReplaced) {
		t.Fatalf("during grace: %v", err)
	}
	now = now.Add(time.Minute)
	c3, p3 := net.Pipe()
	defer c3.Close()
	defer p3.Close()
	if _, event, err := r.Connect("one", a, c3); err != nil || event != nil {
		t.Fatalf("after grace: %+v %v", event, err)
	}
}
