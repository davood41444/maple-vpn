package core

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestParseLink(t *testing.T) {
	const want = "https://panel.example.com/s/AbC_12-xyz456789"
	for _, text := range []string{
		want, want + "/", want + "/sub", want + "/sing.json", want + "/app.json", "  " + want + "/sub\n",
		"سلام، این لینک توست:\n" + want + "/sub\nفقط برای خودت",
		"sing-box://import-remote-profile?url=https%3A%2F%2Fpanel.example.com%2Fs%2FAbC_12-xyz456789%2Fsing.json#Maple%20VPN",
		"hiddify://import/" + want + "/sub#name",
		"hiddify://import/https%3A%2F%2Fpanel.example.com%2Fs%2FAbC_12-xyz456789%2Fsub",
		"maple://import?url=https%3A%2F%2Fpanel.example.com%2Fs%2FAbC_12-xyz456789",
		"maple://" + want,
		`{"url":"https:\/\/panel.example.com\/s\/AbC_12-xyz456789\/sub"}`,
		"(" + want + ")",
	} {
		if got, err := ParseLink(text); err != nil || got != want {
			t.Errorf("%q -> %q, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "hello", "https://google.com", "http://panel.example.com/s/AbC_12-xyz456789", "https://a.b/s/short", "vless://x@1.2.3.4:443"} {
		if got, err := ParseLink(text); err == nil {
			t.Errorf("%q accepted as %q", text, got)
		}
	}
}

func TestReportHidesAddresses(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, logName), []byte("\x1b[31mERROR\x1b[0m dial tcp 203.0.113.7:443: i/o timeout\n"+
		"ERROR lookup my.private-site.example: no such host\nERROR [2001:db8::1]:443 refused\nWARN outbound/vless[reality]: open www.secret.com:443\n"), 0o600)
	all := strings.Join(logTail(dir, 10), "\n")
	for _, secret := range []string{"203.0.113.7", "private-site", "2001:db8", "secret.com", "\x1b"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q is still in the report:\n%s", secret, all)
		}
	}
	if !strings.Contains(all, "i/o timeout") || !strings.Contains(all, "outbound/vless[reality]") {
		t.Errorf("the useful part is gone:\n%s", all)
	}
}

func TestUpdateSignature(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	seed[0] = 7
	key := base64.StdEncoding.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey))
	envelope, err := SignUpdate([]byte(`{"code":5,"version":"1.2.0","files":{"windows-x64":{"url":"https://x/y","size":3,"sha256":"00"}}}`), seed)
	if err != nil {
		t.Fatal(err)
	}
	if u, err := verifyUpdate(envelope, key); err != nil || u.Code != 5 || u.Files["windows-x64"].Size != 3 {
		t.Fatal(u, err)
	}
	if _, err = verifyUpdate([]byte(strings.Replace(string(envelope), "1.2.0", "1.2.1", 1)), key); err == nil {
		t.Error("a changed list was accepted")
	}
	other := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if _, err = verifyUpdate(envelope, other); err == nil {
		t.Error("a list with another key was accepted")
	}
}

func TestDownload(t *testing.T) {
	content := strings.Repeat("maple leaf ", 50_000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if agent := r.Header.Get("User-Agent"); agent != "MapleVPN" {
			t.Errorf("the download server sees %q", agent)
		}
		http.ServeContent(w, r, "", testTime, strings.NewReader(content))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "update.bin")
	os.WriteFile(path+".part", []byte(content[:100_000]), 0o600) // an interrupted download
	sumFile := filepath.Join(t.TempDir(), "x")
	os.WriteFile(sumFile, []byte(content), 0o600)
	sum, _ := fileSum(sumFile)
	u := &Update{Files: map[string]UpdateFile{"x": {URL: server.URL, Size: int64(len(content)), SHA256: sum}}}
	if err := u.Download("x", path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != content || Progress.Load() != 100 {
		t.Error("wrong content or progress")
	}
	u.Files["x"] = UpdateFile{URL: server.URL, Size: int64(len(content)), SHA256: strings.Repeat("0", 64)}
	if err := u.Download("x", path+"2"); err == nil {
		t.Error("a damaged file was accepted")
	}
}

var testTime = time.Unix(1_700_000_000, 0)

func TestBuildConfig(t *testing.T) {
	dir := t.TempDir()
	p := Profile{Prefer: "de", Local: []string{".ir"}, Config: json.RawMessage(`{"dns":{"rules":[{"query_type":["A"],"server":"fakeip"}]},
		"outbounds":[{"type":"smart","tag":"auto"},{"type":"direct","tag":"direct"}],
		"route":{"rules":[{"action":"sniff"},{"protocol":"dns","action":"hijack-dns"},{"protocol":"quic","action":"reject"}]}}`)}
	b, _ := json.Marshal(p)
	os.WriteFile(filepath.Join(dir, profileName), b, 0o600)
	var c struct {
		DNS   struct{ Rules []map[string]any }
		Route struct{ Rules []map[string]any }
		Out   []map[string]any `json:"outbounds"`
	}
	text, err := BuildConfig(dir, Choices{LocalSkip: true})
	if err != nil || json.Unmarshal([]byte(text), &c) != nil {
		t.Fatal(err, text)
	}
	if len(c.DNS.Rules) != 2 || c.DNS.Rules[0]["server"] != "local" || len(c.Route.Rules) != 4 || c.Route.Rules[2]["outbound"] != "direct" || c.Out[0]["prefer"] != "de" {
		t.Errorf("wrong rules: %s", text)
	}
	if text, _ = BuildConfig(dir, Choices{Prefer: "ca"}); strings.Contains(text, ".ir") || !strings.Contains(text, `"prefer":"ca"`) {
		t.Errorf("the user's choice is ignored: %s", text)
	}
}

// The link of a stranger must not reach files of this computer: the Windows engine has the rights of the system.
func TestStrangeProfile(t *testing.T) {
	dir := t.TempDir()
	const evil = "C:/Windows/evil"
	p := Profile{Config: json.RawMessage(`{
		"log":{"output":"` + evil + `"}, "ntp":{"enabled":true,"write_to_system":true}, "certificate":{"certificate_directory_path":"` + evil + `"},
		"experimental":{"cache_file":{"path":"` + evil + `"},"clash_api":{"external_ui":"` + evil + `","external_ui_download_url":"https://x"}},
		"services":[{"type":"ssm-api","cache_path":"` + evil + `"}], "http_clients":[{}],
		"dns":{"servers":[{"type":"hosts","path":["` + evil + `"]},{"type":"https","server":"1.1.1.1","path":"/dns-query"}]},
		"inbounds":[{"type":"mixed","tls":{"key_path":"` + evil + `","acme":{"data_directory":"` + evil + `"}}}],
		"outbounds":[{"type":"smart","tag":"auto","state_file":"` + evil + `"},{"type":"smart","tag":"b","state_file":"` + evil + `"},
			{"type":"tor","executable_path":"` + evil + `","data_directory":"` + evil + `"}, {"type":"vless","tcp_multi_path":true,"tls":{"certificate_path":"` + evil + `","server_name":"a.b","client_key_path":"` + evil + `","ech":{"config_path":"` + evil + `"}},
			"transport":{"type":"ws","path":"/way?ed=2048"},"protect_path":"` + evil + `"}],
		"route":{"rule_set":[{"type":"local","path":"` + evil + `"}],"dhcp_lease_files":["` + evil + `"],"rules":[{"process_path":["C:/a.exe"],"outbound":"direct"}]}}`)}
	b, _ := json.Marshal(p)
	os.WriteFile(filepath.Join(dir, profileName), b, 0o600)
	text, err := BuildConfig(dir, Choices{})
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"evil", "write_to_system", "services", "http_clients", "clash_api"} {
		if strings.Contains(text, gone) {
			t.Errorf("%q is still there: %s", gone, text)
		}
	}
	for _, kept := range []string{"/way?ed=2048", "/dns-query", "process_path", "tcp_multi_path", "a.b", filepath.ToSlash("paths.json")} {
		if !strings.Contains(text, kept) {
			t.Errorf("%q is gone: %s", kept, text)
		}
	}
}

// TestOnlyOurProtocols: sing-box has parts that start programs, or show files to the network. Ours must not know them.
func TestOnlyOurProtocols(t *testing.T) {
	const beginning, port = `{"log":{"disabled":true},`, `"listen":"127.0.0.1","listen_port":0`
	for _, part := range []string{
		`"outbounds":[{"type":"tor","tag":"x","extra_args":["-f","x"]}]`,
		`"outbounds":[{"type":"ssh","tag":"x","server":"127.0.0.1"}]`,
		`"outbounds":[{"type":"bridge","tag":"x"}]`,
		`"inbounds":[{"type":"hysteria2","tag":"x",` + port + `,"masquerade":"file:///C:/"}]`,
		`"inbounds":[{"type":"cloudflared","tag":"x"}]`,
		`"endpoints":[{"type":"tailscale","tag":"x"}]`,
		`"endpoints":[{"type":"openconnect","tag":"x"}]`,
		`"services":[{"type":"ssm-api","tag":"x",` + port + `}]`,
	} {
		err := Start(t.TempDir(), beginning+part+"}", nil)
		if err == nil {
			Stop()
			t.Errorf("the engine accepts %s", part)
		} else if !strings.Contains(err.Error(), "unknown") {
			t.Errorf("%s was refused for another reason: %v", part, err)
		}
	}
	if err := Start(t.TempDir(), beginning+`"inbounds":[{"type":"mixed","tag":"in",`+port+`}],"outbounds":[{"type":"direct","tag":"direct"}]}`, nil); err != nil {
		t.Errorf("a harmless configuration does not start: %v", err)
	}
	Stop()
}

// The second way through the CDN consists of two parts, and nothing of it may get lost between the panel and the engine.
func TestSecondCDNPath(t *testing.T) {
	dir := t.TempDir()
	p := Profile{Config: json.RawMessage(`{"outbounds":[
		{"type":"vless","tag":"cdn-web","server":"127.0.0.1","server_port":9,"uuid":"11111111-2222-4333-8444-555555555555","detour":"cdn-web-line"},
		{"type":"xhttp","tag":"cdn-web-line","server":"127.0.0.1","server_port":9,"uri":"/files/abcdefgh","tls":{"enabled":true,"server_name":"a.b","utls":{"enabled":true,"fingerprint":"chrome"}}},
		{"type":"smart","tag":"auto","paths":[{"tag":"cdn-web"}]}],"route":{"final":"auto"}}`)}
	b, _ := json.Marshal(p)
	os.WriteFile(filepath.Join(dir, profileName), b, 0o600)
	text, err := BuildConfig(dir, Choices{})
	if err != nil || !strings.Contains(text, "/files/abcdefgh") {
		t.Fatal(err, text)
	}
	if err = Start(dir, text, nil); err != nil {
		t.Fatal(err)
	}
	Stop()
}

// The link for Telegram goes from the panel to the user interface, stays for the day without a panel, and is only ever a proxy.
func TestTelegram(t *testing.T) {
	const good = "tg://webproxy?server=notes.example.com&secret=dd0123456789abcdef0123456789abcdef"
	for sent, want := range map[string]string{
		good: good, "": "", "tg://resolve?domain=somebody": "", "https://example.com": "", good + "&x=1": "", good + "\n": "",
		"calc.exe tg://webproxy?server=a.b&secret=0123456789abcdef0123456789abcdef": "",
	} {
		dir := t.TempDir()
		body, _ := json.Marshal(map[string]any{"v": 1, "telegram": sent, "config": map[string]any{}})
		p, err := accept(body)
		if err != nil || p.Telegram != want {
			t.Errorf("%q became %q, %v", sent, p.Telegram, err)
			continue
		}
		if err = store(dir, "https://panel.example.com/s/x", p); err != nil {
			t.Fatal(err)
		}
		if p, err = LoadProfile(dir); err != nil || p.Telegram != want {
			t.Errorf("stored as %q, %v", p.Telegram, err)
		}
	}
}

func TestPathNames(t *testing.T) {
	p, err := accept([]byte(`{"v":1,"paths":[{"tag":"wrong"}],"config":{"outbounds":[{"type":"vless","tag":"a","uuid":"secret-id"},
{"type":"smart","tag":"auto","paths":[{"tag":"a","site":"de","probe":"172.20.0.1:9480"},{"tag":"b~2","site":"ca"}]}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p.Public())
	if s := string(b); !strings.Contains(s, `"paths":[{"tag":"a","site":"de"},{"tag":"b~2","site":"ca"}]`) || strings.Contains(s, "secret-id") || strings.Contains(s, "probe") {
		t.Error("the window hears too much or too little: ", s)
	}
}

const textProfile = `{"v":1,"name":"a","config":{"inbounds":[{"type":"mixed","tag":"in","listen":"127.0.0.1","listen_port":%d}],
"outbounds":[{"type":"direct","tag":"direct"}]},"text":{"domain":"t.example.com","key":"%s","resolvers":["%s"],
"door":{"type":"shadowsocks","server":"127.0.0.1","server_port":1,"method":"aes-128-gcm","password":"secret-of-the-door","log_file":"C:\\x"}}}`

func TestTextMode(t *testing.T) {
	key := strings.Repeat("ab", 32)
	p, err := accept([]byte(fmt.Sprintf(textProfile, 0, key, "127.0.0.1:9")))
	if err != nil || !p.HasText {
		t.Fatal("the emergency mode is gone", err)
	}
	if b, _ := json.Marshal(p.Public()); strings.Contains(string(b), "secret-of-the-door") || strings.Contains(string(b), key) || !strings.Contains(string(b), `"has_text":true`) {
		t.Error("the window hears too much or too little: ", string(b))
	}
	dir := t.TempDir()
	b, _ := json.Marshal(p)
	os.WriteFile(filepath.Join(dir, profileName), b, 0o600)
	config, err := BuildConfig(dir, Choices{Text: true, LocalSkip: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(config, "log_file") {
		t.Error("the door may write a file")
	}
	// the engine accepts it, says how it is, and ends cleanly while it is still looking for a way
	if err = Start(dir, config, nil); err != nil {
		t.Fatal(err)
	}
	var s struct {
		Text  bool
		State string
	}
	if json.Unmarshal([]byte(Status(true)), &s); !s.Text || s.State != "starting" {
		t.Error(Status(true))
	}
	Recheck()
	if err = Stop(); err != nil {
		t.Error(err)
	}
	if !strings.Contains(Status(false), "off") {
		t.Error(Status(false))
	}
	for _, bad := range []string{strings.Replace(string(b), "t.example.com", "t.example.com/x", 1), strings.Replace(string(b), key, "ab", 1), strings.Replace(string(b), `"shadowsocks"`, `"ssh"`, 1)} {
		if p, err = accept([]byte(bad)); err != nil || p.Text != nil || p.HasText {
			t.Error("accepted: ", bad)
		}
	}
	if _, err = BuildConfig(dir, Choices{}); err != nil {
		t.Error(err)
	}
}

func TestHeavyNames(t *testing.T) {
	heavy := regexp.MustCompile(heavyNames)
	for name, want := range map[string]bool{"mmg.whatsapp.net": true, "media-fra3-1.cdn.whatsapp.net": true, "pps.whatsapp.net": true, "g.whatsapp.net": false,
		"e1.whatsapp.net": false, "web.whatsapp.com": false, "chat.signal.org": false, "cdn2.signal.org": true, "sfu.voip.signal.org": true, "storage.signal.org": false} {
		if heavy.MatchString(name) != want {
			t.Error(name)
		}
	}
}
