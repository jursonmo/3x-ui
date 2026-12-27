package xray

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/testport"
	"golang.org/x/net/proxy"
)

// Two authenticated connections must get one account budget in each direction.
// Time at the HTTP server separates upload from download and excludes TCP buffering.
func TestAccountBandwidthConcurrentTransfers(t *testing.T) {
	for _, protocol := range []string{"socks", "vless"} {
		t.Run(protocol, func(t *testing.T) { runBandwidthTransfers(t, protocol) })
	}
}

func runBandwidthTransfers(t *testing.T, protocol string) {
	const size = 16000
	received := make(chan time.Time, 2)
	body := bytes.Repeat([]byte("x"), size)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(data, body) {
			http.Error(w, "bad upload", 400)
			return
		}
		received <- time.Now()
		_, _ = w.Write(body)
	}))
	defer target.Close()
	port := testport.TCP(t)
	config := fmt.Sprintf(`{"accountBandwidth":{"sample":{"uploadKbps":256,"downloadKbps":128}},"inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"auth":"password","accounts":[{"user":"sample","pass":"p"}]}}],"outbounds":[{"protocol":"freedom"}]}`, port)
	// Drive VLESS through a loopback SOCKS entry with a distinct identity.
	if protocol == "vless" {
		const id = "7484c007-5eba-494d-8470-e6dc15bd2233"
		serverPort := testport.TCP(t)
		config = fmt.Sprintf(`{"accountBandwidth":{"limited":{"uploadKbps":256,"downloadKbps":128}},
 "inbounds":[{"tag":"entry","listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"auth":"password","accounts":[{"user":"sample","pass":"p"}]}},
 {"tag":"server","listen":"127.0.0.1","port":%d,"protocol":"vless","settings":{"clients":[{"id":%q,"email":"limited"}],"decryption":"none"}}],
 "outbounds":[{"tag":"direct","protocol":"freedom","settings":{"finalRules":[{"action":"allow","ip":["127.0.0.1/32"]}]}},{"tag":"client","protocol":"vless","settings":{"address":"127.0.0.1","port":%d,"id":%q,"encryption":"none"}}],
 "routing":{"rules":[{"inboundTag":["entry"],"outboundTag":"client"}]}}`, port, serverPort, id, serverPort, id)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunBandwidthCore(ctx, strings.NewReader(config), false) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(3 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("core did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	dial, err := proxy.SOCKS5("tcp", addr, &proxy.Auth{User: "sample", Password: "p"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{DialContext: dial.(proxy.ContextDialer).DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
	results := make(chan error, 2)
	start := time.Now()
	for range 2 {
		go func() {
			resp, err := client.Post(target.URL, "application/octet-stream", bytes.NewReader(body))
			if err == nil {
				defer resp.Body.Close()
				var data []byte
				data, err = io.ReadAll(resp.Body)
				if err == nil && !bytes.Equal(data, body) {
					err = fmt.Errorf("unexpected response body")
				}
			}
			results <- err
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	elapsed := time.Since(start)
	first, last := <-received, <-received
	if last.Before(first) {
		first, last = last, first
	}
	if last.Sub(start) < 850*time.Millisecond || elapsed-first.Sub(start) < 1800*time.Millisecond {
		t.Fatalf("shared limit missed: uploads completed at %v and %v, downloads completed at %v", first.Sub(start), last.Sub(start), elapsed)
	}
	t.Logf("32 kB across two connections: last upload %v, downloads %v after first response", last.Sub(start), elapsed-first.Sub(start))
}
