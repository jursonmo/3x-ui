package xray

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/xtls/xray-core/app/routing"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/uuid"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/proxy/vless"

	"github.com/mhsanaei/3x-ui/v3/internal/deviceseat"
)

const deviceAliasPrefix = "3x-ui.device/"

type deviceBinding struct {
	row     deviceseat.Credential
	manager proxy.UserManager
	parent  *protocol.MemoryUser
}
type deviceDispatcher struct {
	routing.Dispatcher
	instance *core.Instance
	store    deviceseat.Store
	accounts map[string]bool
	seats    deviceseat.Registry
	mu       sync.RWMutex
	bindings map[*protocol.MemoryUser]deviceBinding
}

func (d *deviceDispatcher) refresh(ctx context.Context) error {
	rows, err := d.store.Devices(ctx)
	if err != nil {
		return err
	}
	active := make(map[*protocol.MemoryUser]deviceBinding)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, handler := range d.instance.Inbound.ListHandlers(ctx) {
		users, ok := handler.Proxy.(proxy.UserManager)
		if !ok {
			continue
		}
		for _, row := range rows {
			if !d.accounts[row.Account] {
				continue
			}
			parent := users.GetUser(ctx, row.Account)
			if parent == nil {
				continue
			}
			account, ok := parent.Account.(*vless.MemoryAccount)
			if !ok || account.Reverse != nil {
				continue
			}
			name := fmt.Sprintf("%s%d/%d", deviceAliasPrefix, row.ClientID, row.HwidID)
			user := users.GetUser(ctx, name)
			if binding, ok := d.bindings[user]; ok && binding.parent == parent && binding.row == row {
				active[user] = binding
				continue
			}
			if user != nil {
				continue
			}
			id, parseErr := uuid.ParseString(row.Credential)
			if parseErr != nil {
				return parseErr
			}
			child := *account
			child.ID = protocol.NewID(id)
			user = &protocol.MemoryUser{Email: name, Level: parent.Level, Account: &child}
			if err := users.AddUser(ctx, user); err != nil {
				return err
			}
			active[user] = deviceBinding{row: row, manager: users, parent: parent}
			d.bindings[user] = active[user]
		}
	}
	for user, b := range d.bindings {
		if _, ok := active[user]; !ok && b.manager.GetUser(ctx, user.Email) == user {
			if err := b.manager.RemoveUser(ctx, user.Email); err != nil {
				return err
			}
		}
	}
	d.bindings = active
	return nil
}
func (d *deviceDispatcher) monitor(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := d.refresh(ctx); err != nil && ctx.Err() == nil {
				log.Printf("single-device credential sync: %v", err)
			}
		}
	}
}

func (d *deviceDispatcher) admit(ctx context.Context) (context.Context, error) {
	in := session.InboundFromContext(ctx)
	if in == nil || in.User == nil {
		return ctx, nil
	}
	if d.accounts[in.User.Email] {
		return nil, errors.New("registered device credential required")
	}
	if !strings.HasPrefix(in.User.Email, deviceAliasPrefix) {
		return ctx, nil
	}
	d.mu.RLock()
	b, ok := d.bindings[in.User]
	d.mu.RUnlock()
	if !ok || b.manager.GetUser(ctx, b.row.Account) != b.parent || in.Conn == nil || in.Source.Address == nil {
		return nil, errors.New("device no longer authorized")
	}
	if !in.Source.Address.Family().IsIP() {
		return nil, errors.New("source IP required")
	}
	ip, ok := netip.AddrFromSlice(in.Source.Address.IP())
	if !ok {
		return nil, errors.New("invalid source IP")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	conn := in.Conn
	release, event, err := d.seats.Connect(b.row.Account, deviceseat.Source{Device: b.row.Device, IP: ip}, conn)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(b.parent.Account.(*vless.MemoryAccount).Ctx, func() { _ = conn.Close() })
	context.AfterFunc(ctx, func() { stop(); release() })
	if event != nil {
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err = d.store.Record(auditCtx, b.row.Account, *event); err != nil {
			return nil, err
		}
	}
	scoped := *in
	scoped.User = b.parent
	scoped.CanSpliceCopy = 3
	return session.ContextWithInbound(ctx, &scoped), nil
}
func (d *deviceDispatcher) Dispatch(ctx context.Context, dest xnet.Destination) (*buf.Link, error) {
	ctx, err := d.admit(ctx)
	if err != nil {
		return nil, err
	}
	return d.Dispatcher.Dispatch(ctx, dest)
}
func (d *deviceDispatcher) DispatchLink(ctx context.Context, dest xnet.Destination, link *buf.Link) error {
	ctx, err := d.admit(ctx)
	if err != nil {
		return err
	}
	return d.Dispatcher.DispatchLink(ctx, dest, link)
}
