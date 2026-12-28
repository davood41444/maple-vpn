package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/experimental/deprecated"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/dnsline"
	"github.com/sagernet/sing-box/protocol/smart"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/filemanager"
	"github.com/sagernet/sing/service/pause"
)

// Version and Code are set by the build scripts.
var (
	Version = "0.0.0"
	Code    = "0"
)

// Engine is one running VPN.
type Engine struct {
	box     *box.Box
	cancel  context.CancelFunc
	pause   pause.Manager
	network adapter.NetworkManager
	started time.Time
}

var (
	engineAccess sync.Mutex
	engine       *Engine
)

// Start runs the engine with a complete configuration. extend may add platform services to the context.
func Start(dir, config string, extend func(context.Context) context.Context) error {
	engineAccess.Lock()
	defer engineAccess.Unlock()
	if engine != nil {
		return errors.New("already running")
	}
	connected.Store(true) // before StopTest: a test that begins now sees it
	StopTest()
	trimLog(dir)
	instance, ctx, cancel, err := launch(dir, config, extend)
	if err != nil {
		connected.Store(false)
		return err
	}
	engine = &Engine{box: instance, cancel: cancel, started: time.Now(),
		pause: service.FromContext[pause.Manager](ctx), network: service.FromContext[adapter.NetworkManager](ctx)}
	return nil
}

func launch(dir, config string, extend func(context.Context) context.Context) (*box.Box, context.Context, context.CancelFunc, error) {
	ctx := filemanager.WithDefault(context.Background(), dir, filepath.Join(dir, "tmp"), os.Getuid(), os.Getgid())
	ctx = registries(ctx)
	ctx = service.ContextWith[deprecated.Manager](ctx, deprecated.NewStderrManager(log.StdLogger()))
	if extend != nil {
		ctx = extend(ctx)
	}
	ctx, cancel := context.WithCancel(ctx)
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, []byte(config))
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	if err = instance.Start(); err != nil {
		cancel()
		instance.Close()
		return nil, nil, nil, err
	}
	return instance, ctx, cancel, nil
}

func Stop() error {
	engineAccess.Lock()
	defer engineAccess.Unlock()
	if engine == nil {
		return nil
	}
	e := engine
	engine = nil
	e.cancel()
	err := e.box.Close()
	connected.Store(false)
	debug.FreeOSMemory()
	return err
}

func Running() bool {
	engineAccess.Lock()
	defer engineAccess.Unlock()
	return engine != nil
}

// Started is the unix time of the start, 0 when the VPN is off.
func Started() int64 {
	engineAccess.Lock()
	defer engineAccess.Unlock()
	if engine == nil {
		return 0
	}
	return engine.started.Unix()
}

// Sleep and Wake follow the phone's deep sleep, so that no test runs on a sleeping phone.
func Sleep() {
	engineAccess.Lock()
	defer engineAccess.Unlock()
	if engine != nil && engine.pause != nil {
		engine.pause.DevicePause()
	}
}

func Wake() {
	engineAccess.Lock()
	defer engineAccess.Unlock()
	if engine != nil && engine.pause != nil {
		engine.pause.DeviceWake()
	}
}

// OnChange reports every change of the active path. nil = stop.
func OnChange(f func()) {
	if f == nil {
		smart.Notify.Store(nil)
		dnsline.Notify.Store(nil)
		return
	}
	smart.Notify.Store(&f)
	dnsline.Notify.Store(&f)
}

func Status(events bool) string {
	if line := dnsline.Current(); line != nil {
		return line.StatusJSON(events)
	}
	return smart.StatusJSON(events)
}

func Prefer(v string) {
	if s := smart.Current(); s != nil {
		s.SetPrefer(v)
	}
}

func Recheck() {
	if line := dnsline.Current(); line != nil {
		line.Recheck()
	}
	if s := smart.Current(); s != nil {
		s.Recheck()
	}
}

const logName = "engine.log"

func trimLog(dir string) {
	name := filepath.Join(dir, logName)
	if i, err := os.Stat(name); err == nil && i.Size() > 300_000 {
		os.Remove(name + ".old")
		os.Rename(name, name+".old")
	}
}
