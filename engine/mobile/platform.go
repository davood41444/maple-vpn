package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/control"
	"github.com/sagernet/sing/common/logger"
	"github.com/sagernet/sing/common/x/list"
)

// network is one entry of Platform.Networks.
type network struct {
	Name     string   `json:"name"`
	Index    int      `json:"index"`
	MTU      int      `json:"mtu"`
	Type     string   `json:"type"` // wifi, cellular, ethernet, other
	Metered  bool     `json:"metered"`
	Internet bool     `json:"internet"`
	Addrs    []string `json:"addrs"`
	DNS      []string `json:"dns"`
	Gateways []string `json:"gateways"`
}

type platformInterface struct {
	app     Platform
	manager adapter.NetworkManager
	mu      sync.Mutex
	myName  string
	myAddrs []netip.Addr
}

var _ adapter.PlatformInterface = (*platformInterface)(nil)

func joined(prefixes []netip.Prefix) string {
	var out []string
	for _, p := range prefixes {
		out = append(out, p.String())
	}
	return strings.Join(out, " ")
}

func (w *platformInterface) Initialize(manager adapter.NetworkManager) error {
	w.manager = manager
	return nil
}

func (w *platformInterface) UsePlatformAutoDetectInterfaceControl() bool { return true }

func (w *platformInterface) AutoDetectInterfaceControl(fd int) error {
	if !w.app.Protect(int32(fd)) {
		return errors.New("protect failed")
	}
	return nil
}

func (w *platformInterface) UsePlatformInterface() bool { return true }

func (w *platformInterface) OpenInterface(options *tun.Options, _ option.TunPlatformOptions) (tun.Tun, error) {
	routes, err := options.BuildAutoRouteRanges(true)
	if err != nil {
		return nil, err
	}
	servers, err := options.DNSServerAddress()
	if err != nil {
		return nil, err
	}
	var dns []string
	for _, s := range servers {
		dns = append(dns, s.String())
	}
	addresses := append(append([]netip.Prefix{}, options.Inet4Address...), options.Inet6Address...)
	fd := w.app.OpenTun(int32(options.MTU), joined(addresses), joined(routes), strings.Join(dns, " "))
	if fd < 0 {
		return nil, errors.New("no permission for the VPN")
	}
	if options.Name, err = tunName(fd); err != nil {
		return nil, err
	}
	options.InterfaceMonitor.RegisterMyInterface(options.Name)
	if options.FileDescriptor, err = duplicate(int(fd)); err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.myName, w.myAddrs = options.Name, nil
	for _, p := range addresses {
		w.myAddrs = append(w.myAddrs, p.Addr())
	}
	w.mu.Unlock()
	return tun.New(*options)
}

func (w *platformInterface) ProcessPlatformOptions(option.TunPlatformOptions) error { return nil }
func (w *platformInterface) UsePlatformDefaultInterfaceMonitor() bool               { return true }

func (w *platformInterface) CreateDefaultInterfaceMonitor(logger logger.Logger) tun.DefaultInterfaceMonitor {
	return &NetworkWatcher{owner: w, logger: logger}
}

func (w *platformInterface) UsePlatformNetworkInterfaces() bool { return true }

func (w *platformInterface) NetworkInterfaces() ([]adapter.NetworkInterface, error) {
	var found []network
	if err := json.Unmarshal([]byte(w.app.Networks()), &found); err != nil {
		return nil, err
	}
	w.mu.Lock()
	mine := w.myName
	w.mu.Unlock()
	seen := map[string]bool{mine: true}
	var out []adapter.NetworkInterface
	for _, n := range found {
		if seen[n.Name] {
			continue
		}
		seen[n.Name] = true
		i := adapter.NetworkInterface{Interface: control.Interface{Index: n.Index, MTU: n.MTU, Name: n.Name}, DNSServers: n.DNS, Expensive: n.Metered}
		if n.Internet {
			i.Flags = net.FlagUp | net.FlagRunning
		}
		for _, a := range n.Addrs {
			if p, err := netip.ParsePrefix(a); err == nil {
				i.Addresses = append(i.Addresses, p)
			}
		}
		for _, g := range n.Gateways {
			if a, err := netip.ParseAddr(g); err == nil {
				i.Gateways = append(i.Gateways, a.Unmap().WithZone(""))
			}
		}
		switch n.Type {
		case "wifi":
			i.Type = C.InterfaceTypeWIFI
		case "cellular":
			i.Type = C.InterfaceTypeCellular
		case "ethernet":
			i.Type = C.InterfaceTypeEthernet
		default:
			i.Type = C.InterfaceTypeOther
		}
		out = append(out, i)
	}
	return out, nil
}

func (w *platformInterface) MyInterfaceAddress() []netip.Addr {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.myAddrs
}

// Everything below is not needed by our app.

func (w *platformInterface) UnderNetworkExtension() bool                               { return false }
func (w *platformInterface) NetworkExtensionIncludeAllNetworks() bool                  { return false }
func (w *platformInterface) ClearDNSCache()                                            {}
func (w *platformInterface) RequestPermissionForWIFIState() error                      { return nil }
func (w *platformInterface) ReadWIFIState(context.Context) (s adapter.WIFIState)       { return }
func (w *platformInterface) UsePlatformWIFIMonitor() bool                              { return true }
func (w *platformInterface) UsePlatformConnectionOwnerFinder() bool                    { return false }
func (w *platformInterface) UsePlatformNotification() bool                             { return false }
func (w *platformInterface) SendNotification(*adapter.Notification) error              { return nil }
func (w *platformInterface) CancelNotification(string, int32) error                    { return nil }
func (w *platformInterface) UsePlatformNeighborResolver() bool                         { return false }
func (w *platformInterface) StartNeighborMonitor(adapter.NeighborUpdateListener) error { return nil }
func (w *platformInterface) CloseNeighborMonitor(adapter.NeighborUpdateListener) error { return nil }
func (w *platformInterface) UsePlatformShell() bool                                    { return false }
func (w *platformInterface) CheckPlatformShell() error                                 { return os.ErrInvalid }
func (w *platformInterface) LookupUser(string) (*adapter.PlatformUser, error) {
	return nil, os.ErrInvalid
}
func (w *platformInterface) LookupSFTPServer() (string, error)     { return "", os.ErrInvalid }
func (w *platformInterface) ReadSystemSSHHostKey() ([]byte, error) { return nil, os.ErrInvalid }
func (w *platformInterface) TailscaleHostname() string             { return "" }
func (w *platformInterface) UsePlatformBridge() bool               { return false }

func (w *platformInterface) FindConnectionOwner(*adapter.FindConnectionOwnerRequest) (*adapter.ConnectionOwner, error) {
	return nil, os.ErrInvalid
}

func (w *platformInterface) OpenShellSession(*adapter.PlatformUser, string, []string, string, int32, int32) (adapter.ShellSession, error) {
	return nil, os.ErrInvalid
}

func (w *platformInterface) CreateBridge(adapter.BridgeOptions) (adapter.BridgeSession, error) {
	return nil, os.ErrInvalid
}

// NetworkWatcher tells the engine which network the phone is using.
type NetworkWatcher struct {
	owner     *platformInterface
	logger    logger.Logger
	mu        sync.Mutex
	callbacks list.List[tun.DefaultInterfaceUpdateCallback]
	current   *control.Interface
	known     bool
	id        string
	mine      []string
}

var _ tun.DefaultInterfaceMonitor = (*NetworkWatcher)(nil)

// Changed is called by the app: index -1 means that there is no network at all. id tells one Wi-Fi from another.
func (m *NetworkWatcher) Changed(name string, index int32, id string) {
	onGo(func() { m.changed(name, int(index), id) })
}

func (m *NetworkWatcher) changed(name string, index int, id string) {
	if err := m.owner.manager.UpdateInterfaces(); err != nil {
		m.logger.Error("update interfaces: ", err)
	}
	m.mu.Lock()
	old := m.current
	var next *control.Interface
	if index >= 0 {
		found, err := m.owner.manager.InterfaceFinder().ByIndex(index)
		if err != nil {
			m.mu.Unlock()
			m.logger.Error("find interface ", name, ": ", err)
			return
		}
		next = found
	}
	if m.known && m.id == id && (old == nil) == (next == nil) && (old == nil || old.Name == next.Name && old.Index == next.Index) {
		m.mu.Unlock()
		return
	}
	m.current, m.known, m.id = next, true, id
	callbacks := m.callbacks.Array()
	m.mu.Unlock()
	for _, callback := range callbacks {
		callback(next, 0)
	}
}

func (m *NetworkWatcher) Start() error {
	m.owner.app.WatchNetwork(m)
	return nil
}

func (m *NetworkWatcher) Close() error {
	m.owner.app.WatchNetwork(nil)
	return nil
}

func (m *NetworkWatcher) DefaultInterface() *control.Interface {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

func (m *NetworkWatcher) OverrideAndroidVPN() bool { return false }
func (m *NetworkWatcher) AndroidVPNEnabled() bool  { return false }

func (m *NetworkWatcher) RegisterCallback(callback tun.DefaultInterfaceUpdateCallback) *list.Element[tun.DefaultInterfaceUpdateCallback] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.callbacks.PushBack(callback)
}

func (m *NetworkWatcher) UnregisterCallback(element *list.Element[tun.DefaultInterfaceUpdateCallback]) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callbacks.Remove(element)
}

func (m *NetworkWatcher) RegisterMyInterface(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mine = append(m.mine, name)
}

func (m *NetworkWatcher) MyInterfaces() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mine
}
