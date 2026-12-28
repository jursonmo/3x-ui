package xray

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/xtls/xray-core/common/protocol"

	"github.com/mhsanaei/3x-ui/v3/internal/deviceseat"

	"github.com/xtls/xray-core/app/routing"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	"golang.org/x/time/rate"
)

type AccountBandwidth struct {
	UploadKbps   int32 `json:"uploadKbps"`
	DownloadKbps int32 `json:"downloadKbps"`
}

type accountBuckets struct{ up, down *rate.Limiter }
type bandwidthDispatcher struct {
	routing.Dispatcher
	accounts map[string]accountBuckets
}

func bandwidthBucket(kbps int32) *rate.Limiter {
	if kbps <= 0 {
		return nil
	}
	bytesPerSecond := int64(kbps) * 125
	// Allow up to 100 ms of credit, capped at one normal Xray buffer.
	return rate.NewLimiter(rate.Limit(bytesPerSecond), int(min(bytesPerSecond/10, int64(buf.Size))))
}

func (d bandwidthDispatcher) sessionLimits(ctx context.Context) (context.Context, accountBuckets) {
	inbound := session.InboundFromContext(ctx)
	if inbound == nil || inbound.User == nil {
		return ctx, accountBuckets{}
	}
	b, ok := d.accounts[inbound.User.Email]
	if ok {
		// Give the outbound its own session metadata so splice cannot bypass pacing.
		limited := *inbound
		limited.CanSpliceCopy = 3
		ctx = session.ContextWithInbound(ctx, &limited)
	}
	return ctx, b
}

func (d bandwidthDispatcher) Dispatch(ctx context.Context, dest xnet.Destination) (*buf.Link, error) {
	ctx, b := d.sessionLimits(ctx)
	link, err := d.Dispatcher.Dispatch(ctx, dest)
	if err == nil {
		wrapBandwidth(ctx, link, b.down, b.up)
	}
	return link, err
}
func (d bandwidthDispatcher) DispatchLink(ctx context.Context, dest xnet.Destination, link *buf.Link) error {
	ctx, b := d.sessionLimits(ctx)
	wrapBandwidth(ctx, link, b.up, b.down)
	return d.Dispatcher.DispatchLink(ctx, dest, link)
}

func wrapBandwidth(ctx context.Context, link *buf.Link, read, write *rate.Limiter) {
	if read != nil {
		readCtx, cancel := context.WithCancel(ctx)
		link.Reader = &pacedReader{link.Reader, readCtx, read, cancel}
	}
	if write != nil {
		writeCtx, cancel := context.WithCancel(ctx)
		link.Writer = &pacedWriter{link.Writer, writeCtx, write, cancel}
	}
}

// Charge the full payload without splitting datagrams or losing endpoint metadata.
func waitBandwidth(ctx context.Context, lim *rate.Limiter, n int) error {
	for n > 0 {
		chunk := min(n, lim.Burst())
		if err := lim.WaitN(ctx, chunk); err != nil {
			return err
		}
		n -= chunk
	}
	return nil
}

type pacedReader struct {
	buf.Reader
	ctx    context.Context
	lim    *rate.Limiter
	cancel context.CancelFunc
}

func (r *pacedReader) ReadMultiBuffer() (buf.MultiBuffer, error) {
	mb, err := r.Reader.ReadMultiBuffer()
	if waitErr := waitBandwidth(r.ctx, r.lim, int(mb.Len())); waitErr != nil {
		buf.ReleaseMulti(mb)
		return nil, waitErr
	}
	return mb, err
}
func (r *pacedReader) Interrupt()   { r.cancel(); _ = common.Interrupt(r.Reader) }
func (r *pacedReader) Close() error { r.cancel(); return common.Close(r.Reader) }

type pacedWriter struct {
	buf.Writer
	ctx    context.Context
	lim    *rate.Limiter
	cancel context.CancelFunc
}

func (w *pacedWriter) WriteMultiBuffer(mb buf.MultiBuffer) error {
	if len(mb) == 0 {
		return w.Writer.WriteMultiBuffer(mb)
	}
	for len(mb) > 0 {
		var packet *buf.Buffer
		mb, packet = buf.SplitFirst(mb)
		if packet == nil {
			continue
		}
		if err := waitBandwidth(w.ctx, w.lim, int(packet.Len())); err != nil {
			packet.Release()
			buf.ReleaseMulti(mb)
			return err
		}
		if err := w.Writer.WriteMultiBuffer(buf.MultiBuffer{packet}); err != nil {
			buf.ReleaseMulti(mb)
			return err
		}
	}
	return nil
}
func (w *pacedWriter) Interrupt()   { w.cancel(); _ = common.Interrupt(w.Writer) }
func (w *pacedWriter) Close() error { w.cancel(); return common.Close(w.Writer) }

// RunBandwidthCore runs in a managed child, with the same pinned Xray implementation
// used by the panel API. Install the dispatcher before constructing any inbound,
// including handlers added later through Xray's management API.
func RunBandwidthCore(ctx context.Context, input io.Reader, checkOnly bool) error {
	return RunManagedCore(ctx, input, checkOnly, nil)
}

func RunManagedCore(ctx context.Context, input io.Reader, checkOnly bool, openStore func() (deviceseat.Store, error)) error {
	data, err := io.ReadAll(input)
	if err != nil {
		return err
	}
	var settings struct {
		DeviceAccounts map[string]bool             `json:"deviceAccounts"`
		Limits         map[string]AccountBandwidth `json:"accountBandwidth"`
	}
	if err = json.Unmarshal(data, &settings); err != nil {
		return err
	}
	ensureXrayAssetLocation()
	cfg, err := serial.LoadJSONConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	inbounds := cfg.Inbound
	cfg.Inbound = nil
	instance, err := core.New(cfg)
	if err != nil {
		return err
	}
	defer instance.Close()
	buckets := make(map[string]accountBuckets, len(settings.Limits))
	for email, r := range settings.Limits {
		if r.UploadKbps < 0 || r.DownloadKbps < 0 {
			return fmt.Errorf("negative bandwidth for %q", email)
		}
		buckets[email] = accountBuckets{bandwidthBucket(r.UploadKbps), bandwidthBucket(r.DownloadKbps)}
	}
	instance.Dispatcher = bandwidthDispatcher{instance.Dispatcher, buckets}
	var devices *deviceDispatcher
	if len(settings.DeviceAccounts) > 0 {
		devices = &deviceDispatcher{Dispatcher: instance.Dispatcher, instance: instance, accounts: settings.DeviceAccounts, bindings: make(map[*protocol.MemoryUser]deviceBinding)}
		instance.Dispatcher = devices
	}
	for _, in := range inbounds {
		if err := core.AddInboundHandler(instance, in); err != nil {
			return err
		}
	}
	if checkOnly {
		return nil
	}
	if devices != nil {
		if openStore == nil {
			return fmt.Errorf("single-device credential store required")
		}
		devices.store, err = openStore()
		if err != nil {
			return err
		}
		if err = devices.refresh(ctx); err != nil {
			return err
		}
	}
	if err := instance.Start(); err != nil {
		return err
	}
	if devices != nil {
		devices.monitor(ctx)
	}
	<-ctx.Done()
	return nil
}
