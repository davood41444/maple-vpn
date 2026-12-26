package core

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fid  = "11111111-2222-4333-8444-555555555555"
	fkey = "TGDsYwLrijSJoMQ6r87FqYRgiTZ1gfMCO3_f-REI49A"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

var goodLinks = map[string]string{ // link -> what must be in the outbound
	"vless://" + fid + "@1.2.3.4:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.x.com&fp=firefox&pbk=" + fkey + "&sid=0123abcd&type=tcp#My%20Server":                   `"flow":"xtls-rprx-vision"|"public_key":"` + fkey + `"|"short_id":"0123abcd"|"fingerprint":"firefox"|"server_name":"www.x.com"`,
	"vless://" + fid + "@[2001:db8::1]:8443?security=tls&type=ws&host=a.b&path=%2Fway%3Fed%3D2048":                                                                                         `"server":"2001:db8::1"|"max_early_data":2048|"path":"/way"|"Host":"a.b"|"server_name":"a.b"|"alpn":["http/1.1"]`,
	"vless://" + fid + "@a.b:443?security=tls&type=grpc&serviceName=gg":                                                                                                                    `"service_name":"gg"|"type":"grpc"`,
	"vless://" + fid + "@a.b:443?security=tls&type=xhttp&path=/x&mode=auto&host=c.d":                                                                                                       `"detour":"server-1-line"|"type":"xhttp"|"uri":"/x"|"host":"c.d"`,
	"vless://" + fid + "@a.b:80?type=httpupgrade&path=x&host=c.d":                                                                                                                          `"type":"httpupgrade"|"path":"/x"`,
	"vmess://" + b64(`{"v":"2","ps":"نام سرور","add":"a.b","port":"443","id":"`+fid+`","aid":"0","scy":"auto","net":"ws","type":"none","host":"h.i","path":"/p","tls":"tls","sni":"s.t"}`): `"type":"vmess"|"security":"auto"|"server_name":"s.t"|"Host":"h.i"`,
	"vmess://" + b64(`{"add":"1.2.3.4","port":80,"id":"`+fid+`","aid":4,"net":"tcp","type":"http","host":"h.i","path":"/"}`):                                                               `"alter_id":4|"type":"http"|"method":"GET"`,
	"trojan://p%40ss%3Aw@a.b:443?sni=x.y&allowInsecure=1#t":                                                                                                                                `"password":"p@ss:w"|"insecure":true|"server_name":"x.y"`,
	"ss://" + b64("aes-256-gcm:secret") + "@1.2.3.4:8388#x":                                                                                                                                `"method":"aes-256-gcm"|"password":"secret"`,
	"ss://2022-blake3-aes-128-gcm:MDEyMzQ1Njc4OWFiY2RlZg%3D%3D%3AMDEyMzQ1Njc4OWFiY2RlZg%3D%3D@a.b:1":                                                                                       `"password":"MDEyMzQ1Njc4OWFiY2RlZg==:MDEyMzQ1Njc4OWFiY2RlZg=="`,
	"ss://" + b64("chacha20-ietf-poly1305:pw@1.2.3.4:99") + "#old":                                                                                                                         `"server":"1.2.3.4"|"password":"pw"|"server_port":99`,
	"ss://" + b64("aes-128-gcm:pw") + "@a.b:1/?plugin=obfs-local%3Bobfs%3Dtls":                                                                                                             `"plugin":"obfs-local"|"plugin_opts":"obfs=tls"`,
	"hysteria2://pw@a.b?obfs=salamander&obfs-password=oo&sni=c.d&insecure=1":                                                                                                               `"server_port":443|"salamander"|"password":"oo"`,
	"hy2://user:pw@a.b:1?mport=2000-3000,5":                                                                                                                                                `"password":"user:pw"|"server_ports":["2000:3000","5:5"]`,
	"tuic://" + fid + ":pw@a.b:443?congestion_control=bbr&alpn=h3":                                                                                                                         `"congestion_control":"bbr"|"password":"pw"`,
}

func TestForeignLinks(t *testing.T) {
	all := []string{}
	for link, want := range goodLinks {
		got, err := ParseLink("سلام! این لینک:\n" + link + "\nخوش باشی")
		if err != nil || got != link {
			t.Errorf("%s -> %q %v", link, got, err)
			continue
		}
		dir := t.TempDir()
		p, changed, err := Fetch(dir, got, false)
		if err != nil || !changed || !p.Foreign {
			t.Errorf("%s: %v", link, err)
			continue
		}
		if p.Name != clean(p.Name) || strings.Contains(link, "#My%20Server") && p.Name != "My Server" {
			t.Errorf("name %q", p.Name)
		}
		if _, changed, _ = Fetch(dir, got, false); changed {
			t.Errorf("%s: the same link counts as a change", link)
		}
		for _, w := range strings.Split(want, "|") {
			if !strings.Contains(string(p.Config), w) {
				t.Errorf("%s: %s is missing in %s", link, w, p.Config)
			}
		}
		text, err := BuildConfig(dir, Choices{LocalSkip: true})
		if err != nil {
			t.Fatal(err)
		}
		var c m
		json.Unmarshal([]byte(text), &c)
		c["inbounds"] = []any{} // a VPN interface needs rights
		b, _ := json.Marshal(c)
		if err = Start(dir, string(b), nil); err != nil { // the engine understands every part of it
			t.Errorf("%s: the engine says %v", link, err)
		}
		Stop()
		all = append(all, link)
	}
	list := strings.Join(all, "\n")
	for _, text := range []string{list, b64(list), strings.Join(all, "  "), list + "\nvless://broken@x:1\nssr://abc"} {
		got, err := ParseLink(text)
		if err != nil || strings.Count(got, "\n") != len(all)-1 {
			t.Errorf("a list: %v, %d lines", err, strings.Count(got, "\n")+1)
		}
		if again, _ := ParseLink(got); again != got {
			t.Error("the kept link is read differently")
		}
	}
	p, err := foreignProfile(list)
	if err != nil || p.Name != "" || strings.Count(string(p.Config), `"site":"other"`) != len(all) {
		t.Error("a profile of several servers", err)
	}
}

func TestBadForeignLinks(t *testing.T) {
	for _, link := range []string{
		"vless://x@1.2.3.4:443", "vless://" + fid + "@1.2.3.4", "vless://" + fid + "@1.2.3.4:99999", "vless://" + fid + "@a.b:1?type=kcp",
		"vless://" + fid + "@a.b:1?security=reality&pbk=short", "vless://" + fid + "@a.b:1?security=reality&pbk=" + fkey + "&sid=xyz",
		"vless://" + fid + "@a.b:1?encryption=mlkem768x25519plus.native", "vless://" + fid + "@a/../b:1", "vmess://bm9wZQ==", "vmess://" + b64(`{"add":"a.b"}`),
		"ss://" + b64("rc4-md5:pw") + "@a.b:1", "ss://2022-blake3-aes-256-gcm:MDEyMzQ1Njc4OWFiY2RlZg%3D%3D@a.b:1", "ss://" + b64("none:pw") + "@a.b:1", "ss://" + b64("aes-128-gcm:pw") + "@a.b:1?plugin=C%3A%5Cevil.exe",
		"hysteria2://pw@a.b:1?mport=x", "tuic://x:y@a.b:1", "wireguard://x@a.b:1", "ssr://abc", "class://a@b:1",
	} {
		if got, err := ParseLink(link); err == nil {
			t.Errorf("%s accepted as %q", link, got)
		}
	}
	if n := clean("a\u202eb\nc" + strings.Repeat("x", 60)); strings.ContainsAny(n, "\u202e\n") || len([]rune(n)) > 40 {
		t.Errorf("%q", n)
	}
	if err := Report(t.TempDir(), "ss://x@a.b:1", "", ""); err == nil || err.Error() != "nobody to tell" {
		t.Error("a report about somebody else's server left the phone")
	}
	// back to a subscription: its own link still goes to the panel
	if got, err := ParseLink("https://panel.example.com/s/AbC_12-xyz456789/sub"); err != nil || isForeign(got) {
		t.Error(got, err)
	}
	dir := t.TempDir()
	if _, _, err := Fetch(dir, "vless://x@y:1", false); err == nil || err.Error() != "link" {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dir, profileName)); err == nil {
		t.Error("a bad link left a profile")
	}
}
