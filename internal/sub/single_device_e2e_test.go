package sub

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/deviceseat"
	"github.com/mhsanaei/3x-ui/v3/internal/testport"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestSingleDeviceVLESSSubscriptionTakeover(t *testing.T) {
	router, sub := initHwidSubRouter(t, 0)
	const email = "route@example.com"
	const base = "11111111-2222-4333-8444-555555555555"
	if err := database.GetDB().Model(&model.ClientRecord{}).Where("email = ?", email).Update("single_device_online", true).Error; err != nil {
		t.Fatal(err)
	}
	fetch := func(hwid string) uuid.UUID {
		t.Helper()
		rec := requestSub(t, router, http.MethodGet, "/sub/"+sub, hwid, "")
		if rec.Code != 200 {
			t.Fatalf("subscription response %d", rec.Code)
		}
		body := strings.TrimSpace(rec.Body.String())
		if raw, err := base64.StdEncoding.DecodeString(body); err == nil {
			body = string(raw)
		}
		for line := range strings.SplitSeq(body, "\n") {
			u, err := url.Parse(strings.TrimSpace(line))
			if err == nil && u.Scheme == "vless" && u.User != nil {
				id, err := uuid.Parse(u.User.Username())
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
		}
		t.Fatal("missing VLESS link")
		return uuid.Nil
	}
	phone := fetch("hwid-phone")
	for _, prefix := range []string{"/json/", "/clash/"} {
		r := requestSub(t, router, http.MethodGet, prefix+sub+"?view=raw", "hwid-phone", "")
		if r.Code != 200 || !strings.Contains(r.Body.String(), phone.String()) || strings.Contains(r.Body.String(), base) {
			t.Fatalf("device credential missing from %s subscription (%d)", prefix, r.Code)
		}
	}
	noDevice := requestSub(t, router, http.MethodGet, "/sub/"+sub, "", "")
	if leaked, err := base64.StdEncoding.DecodeString(noDevice.Body.String()); err == nil && strings.Contains(string(leaked), "vless://") {
		t.Fatal("missing HWID returned a usable link")
	}
	if phone == uuid.MustParse(base) {
		t.Fatal("subscription leaked account credential")
	}
	echo, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, e := echo.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	port := testport.TCP(t)
	otherID := uuid.New()
	target := echo.Addr().(*net.TCPAddr).Port
	cfg := fmt.Sprintf(`{"deviceAccounts":{%q:true},"inbounds":[{"tag":"local","listen":"127.0.0.1","port":%d,"protocol":"vless","settings":{"decryption":"none","clients":[{"id":%q,"email":%q},{"id":%q,"email":"another-account"}]}}],"outbounds":[{"protocol":"freedom","settings":{"finalRules":[{"action":"allow","ip":["127.0.0.1/32"]}]}}]}`, email, port, base, email, otherID.String())
	var nodeConfig map[string]any
	if err := json.Unmarshal([]byte(cfg), &nodeConfig); err != nil {
		t.Fatal(err)
	}
	inbounds := nodeConfig["inbounds"].([]any)
	v6 := maps.Clone(inbounds[0].(map[string]any))
	v6["listen"] = "::1"
	v6["tag"] = "ipv6"
	nodeConfig["inbounds"] = append(inbounds, v6)
	data, err := json.Marshal(nodeConfig)
	if err != nil {
		t.Fatal(err)
	}
	cfg = string(data)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- xray.RunManagedCore(ctx, strings.NewReader(cfg), false, func() (deviceseat.Store, error) { return service.DeviceSeatStore{}, nil })
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	endpoint := fmt.Sprintf("127.0.0.1:%d", port)
	dial := func(id uuid.UUID) (net.Conn, error) {
		c, err := net.DialTimeout("tcp", endpoint, time.Second)
		if err != nil {
			return nil, err
		}
		_ = c.SetDeadline(time.Now().Add(time.Second))
		header := append([]byte{0}, id[:]...)
		header = append(header, 0, 1)
		header = binary.BigEndian.AppendUint16(header, uint16(target))
		header = append(header, 1, 127, 0, 0, 1, 'a')
		if _, err = c.Write(header); err == nil {
			var b [3]byte
			_, err = io.ReadFull(c, b[:])
			if err == nil && b != [3]byte{0, 0, 'a'} {
				err = errors.New("incorrect VLESS echo")
			}
		}
		if err != nil {
			c.Close()
			return nil, err
		}
		return c, nil
	}
	open := func(id uuid.UUID) net.Conn {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			c, err := dial(id)
			if err == nil {
				t.Cleanup(func() { c.Close() })
				return c
			}
			if time.Now().After(deadline) {
				t.Fatalf("device connection failed: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	active := open(phone)
	second := open(phone)
	other := open(otherID)
	laptop := fetch("hwid-laptop")
	if laptop == phone || fetch("hwid-phone") != phone {
		t.Fatal("device credential assignment changed")
	}
	verify := func(c net.Conn) error {
		c.SetDeadline(time.Now().Add(time.Second))
		if _, err := c.Write([]byte{'b'}); err != nil {
			return err
		}
		var b [1]byte
		_, err := io.ReadFull(c, b[:])
		if err == nil && b[0] != 'b' {
			return errors.New("wrong echo")
		}
		return err
	}
	if err := verify(active); err != nil {
		t.Fatalf("subscription fetch interrupted phone: %v", err)
	}
	current := open(laptop)
	if err := verify(active); err == nil {
		t.Fatal("phone still forwards after takeover")
	}
	if err := verify(second); err == nil {
		t.Fatal("second phone stream survived takeover")
	}
	if err := verify(other); err != nil {
		t.Fatalf("unrelated account at same IP was interrupted: %v", err)
	}
	if c, err := dial(phone); err == nil {
		c.Close()
		t.Fatal("old device reclaimed seat")
	}
	if c, err := dial(uuid.MustParse(base)); err == nil {
		c.Close()
		t.Fatal("base credential bypassed seat")
	}
	if err := verify(current); err != nil {
		t.Fatalf("laptop interrupted: %v", err)
	}
	rows, err := new(service.ClientService).DeviceTakeovers(ctx)
	if err != nil || len(rows) != 1 || rows[0].Email != email || rows[0].Closed != 2 || rows[0].OldDevice == rows[0].NewDevice || rows[0].OldIP != "127.0.0.1" || rows[0].NewIP != "127.0.0.1" {
		t.Fatalf("unexpected audit rows %+v: %v", rows, err)
	}
	endpoint = fmt.Sprintf("[::1]:%d", port)
	onIPv6 := open(laptop)
	if err := verify(current); err == nil {
		t.Fatal("old IPv4 stream survived IPv6 takeover")
	}
	endpoint = fmt.Sprintf("127.0.0.1:%d", port)
	if c, err := dial(laptop); err == nil {
		c.Close()
		t.Fatal("old IPv4 source reclaimed seat")
	}
	if err := verify(onIPv6); err != nil {
		t.Fatalf("IPv6 seat interrupted: %v", err)
	}
	rows, err = new(service.ClientService).DeviceTakeovers(ctx)
	if err != nil || len(rows) != 2 || rows[0].OldDevice != rows[0].NewDevice || rows[0].OldIP != "127.0.0.1" || rows[0].NewIP != "::1" {
		t.Fatalf("unexpected IP takeover: %+v %v", rows, err)
	}

}
