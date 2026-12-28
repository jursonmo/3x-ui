package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestSingleDeviceSwitchAppliesOnlyToLocalVLESS(t *testing.T) {
	setupBulkDB(t)
	const email = "device-policy@example.test"
	svc, ibs := new(ClientService), new(InboundService)
	ib := seedInboundSettingsReadTest(t, 23601, model.VLESS, `{"clients":[],"decryption":"none"}`)
	trojan := seedInboundSettingsReadTest(t, 23602, model.Trojan, `{"clients":[]}`)
	c := model.Client{Email: email, SubID: "device-policy", Enable: true}
	if _, err := svc.Create(ibs, &ClientCreatePayload{Client: c, InboundIds: []int{ib.Id}}); err != nil {
		t.Fatal(err)
	}
	c.SingleDeviceOnline = true
	changed, err := svc.UpdateByEmail(ibs, email, c, 1)
	if err != nil || !changed {
		t.Fatalf("switch on: reload=%v err=%v", changed, err)
	}
	var rec model.ClientRecord
	if err := database.GetDB().Where("email = ?", email).Take(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if !rec.SingleDeviceOnline || rec.LimitHwid != 0 {
		t.Fatalf("saved policy online=%v limitHwid=%d", rec.SingleDeviceOnline, rec.LimitHwid)
	}
	cfg, err := new(XrayService).GetXrayConfig()
	if err != nil || !cfg.DeviceAccounts[email] {
		t.Fatalf("missing managed-core policy: %v", err)
	}
	if _, err = svc.AttachByEmail(ibs, email, []int{trojan.Id}); err == nil {
		t.Fatal("attached protected client to Trojan")
	}
	node := seedRoutingNode(t, "device-seat-node")
	remote := seedInboundSettingsReadTest(t, 23603, model.VLESS, `{"clients":[],"decryption":"none"}`)
	if err := database.GetDB().Model(remote).Update("node_id", node.Id).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AttachByEmail(ibs, email, []int{remote.Id}); err == nil {
		t.Fatal("attached protected client to a remote VLESS inbound")
	}
	c.Email = "mixed@example.test"
	if _, err = svc.Create(ibs, &ClientCreatePayload{Client: c, InboundIds: []int{ib.Id, trojan.Id}}); err == nil {
		t.Fatal("mixed create unexpectedly succeeded")
	}
	c.Email = email
	c.SingleDeviceOnline = false
	changed, err = svc.UpdateByEmail(ibs, email, c, 0)
	if err != nil || !changed {
		t.Fatalf("switch off: reload=%v err=%v", changed, err)
	}
	cfg, err = new(XrayService).GetXrayConfig()
	if err != nil || cfg.DeviceAccounts[email] {
		t.Fatalf("stale managed-core policy: %v", err)
	}
}
