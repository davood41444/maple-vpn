package core

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/sagernet/sing-box/protocol/smart"
)

// The user may ask before connecting which paths of a server are open. An engine of its own runs for that, without the
// VPN interface. It never runs beside the VPN: its answers would come through the VPN.
var (
	testAccess sync.Mutex // one test at a time
	testState  sync.Mutex
	testStop   context.CancelFunc
	testDone   chan struct{}
	testStatus = `{"state":"off"}`
	connected  atomic.Bool // the VPN is on, or about to be
)

// TestStatus is the state of the running or last test, in the form of Status.
func TestStatus() string {
	testState.Lock()
	defer testState.Unlock()
	return testStatus
}

// StopTest ends a running test and waits for its end.
func StopTest() {
	testState.Lock()
	stop, done := testStop, testDone
	testState.Unlock()
	if stop != nil {
		stop()
		<-done
	}
}

// Test measures all paths of link. progress is called after every result, never by two at once.
func Test(dir, link string, speed bool, extend func(context.Context) context.Context, progress func()) error {
	testAccess.Lock()
	defer testAccess.Unlock()
	link = strings.TrimSpace(link)
	p := lastOf(dir, link)
	if p == nil {
		var err error
		if p, _, err = Fetch(dir, link, false); err != nil {
			return err
		}
	}
	config, err := testConfig(p.Config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	testState.Lock()
	testStop, testDone, testStatus = cancel, done, `{"state":"starting"}`
	testState.Unlock()
	defer func() {
		testState.Lock()
		testStop = nil
		testState.Unlock()
		close(done)
	}()
	if connected.Load() {
		return errors.New("connected")
	}
	instance, _, end, err := launch(dir, config, extend)
	if err != nil {
		return err
	}
	defer instance.Close()
	defer end()
	var s *smart.Smart
	for _, o := range instance.Outbound().Outbounds() {
		if found, ok := o.(*smart.Smart); ok {
			s = found
		}
	}
	if s == nil {
		return errors.New("engine")
	}
	var order sync.Mutex
	s.Measure(ctx, speed, func() {
		order.Lock()
		defer order.Unlock()
		if ctx.Err() != nil {
			return
		}
		b, _ := json.Marshal(s.Status(false))
		testState.Lock()
		testStatus = string(b)
		testState.Unlock()
		if progress != nil {
			progress()
		}
	})
	if ctx.Err() != nil {
		return errors.New("stopped")
	}
	if s.Status(false).Net == "none" {
		return errors.New("network")
	}
	return nil
}

// testConfig keeps the paths of a configuration and takes the VPN away.
func testConfig(raw json.RawMessage) (string, error) {
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", err
	}
	tame(c)
	delete(c, "inbounds")
	delete(c, "experimental")
	delete(object(c, "route"), "rules")
	delete(object(c, "route"), "rule_set")
	c["log"] = map[string]any{"disabled": true}
	outs, _ := c["outbounds"].([]any)
	for _, o := range outs {
		if m, ok := o.(map[string]any); ok && m["type"] == "smart" {
			m["measure"] = true
			delete(m, "state_file")
		}
	}
	b, err := json.Marshal(c)
	return string(b), err
}
