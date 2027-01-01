// Command register gets an identity for the WARP network of Cloudflare, without a name or an address of anybody, and
// writes what the outbound "warp" needs into a file:
//
//	go run ./engine/warp/register identity.json
//
// Whoever runs it agrees to https://www.cloudflare.com/application/terms/. In Iran this step is often blocked, so it is
// done elsewhere. The requests are those of usque (MIT, github.com/Diniboy1123/usque).
package main

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

const api = "https://api.cloudflareclient.com/v0a4471/reg"

func must[T any](v T, err error) T {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return v
}

type account struct {
	ID     string `json:"id"`
	Token  string `json:"token"`
	Config struct {
		Peers []struct {
			PublicKey string `json:"public_key"`
			Endpoint  struct {
				V4, V6, Host string
			} `json:"endpoint"`
		} `json:"peers"`
		Interface struct {
			Addresses struct{ V4, V6 string } `json:"addresses"`
		} `json:"interface"`
	} `json:"config"`
}

func call(method, url, token string, body any) (a account) {
	r := must(http.NewRequest(method, url, bytes.NewReader(must(json.Marshal(body)))))
	r.Header.Set("User-Agent", "WARP for Android")
	r.Header.Set("CF-Client-Version", "a-6.35-4471")
	r.Header.Set("Content-Type", "application/json; charset=UTF-8")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := must((&http.Client{Timeout: 30 * time.Second}).Do(r))
	defer w.Body.Close()
	data := must(io.ReadAll(w.Body))
	if w.StatusCode != http.StatusOK {
		must(0, fmt.Errorf("%s: %.300s", w.Status, data))
	}
	must(0, json.Unmarshal(data, &a))
	return
}

func main() {
	if len(os.Args) != 2 {
		must(0, fmt.Errorf("usage: register <file>"))
	}
	if _, err := os.Stat(os.Args[1]); err == nil {
		must(0, fmt.Errorf("%s is there already", os.Args[1]))
	}
	serial := make([]byte, 8)
	rand.Read(serial)
	first := call("POST", api, "", map[string]any{
		"key": base64.StdEncoding.EncodeToString(must(ecdh.X25519().GenerateKey(rand.Reader)).PublicKey().Bytes()), "install_id": "", "fcm_token": "",
		"tos": time.Now().Format("2006-01-02T15:04:05.000-07:00"), "model": "PC", "serial_number": hex.EncodeToString(serial), "os_version": "",
		"key_type": "curve25519", "tunnel_type": "wireguard", "locale": "en_US",
	})
	key := must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	a := call("PATCH", api+"/"+first.ID, first.Token, map[string]any{
		"key": base64.StdEncoding.EncodeToString(must(x509.MarshalPKIXPublicKey(&key.PublicKey))), "key_type": "secp256r1", "tunnel_type": "masque",
	})
	if len(a.Config.Peers) == 0 {
		must(0, fmt.Errorf("the answer names no server"))
	}
	block, _ := pem.Decode([]byte(a.Config.Peers[0].PublicKey))
	if block == nil {
		must(0, fmt.Errorf("the answer has no key of the server"))
	}
	pin := sha256.Sum256(block.Bytes)
	out := must(json.MarshalIndent(map[string]any{
		"private_key": base64.StdEncoding.EncodeToString(must(x509.MarshalECPrivateKey(key))),
		"peer":        base64.StdEncoding.EncodeToString(pin[:]),
		"address":     []string{a.Config.Interface.Addresses.V4, a.Config.Interface.Addresses.V6},
		"udp_server":  a.Config.Peers[0].Endpoint.V4,
		"id":          a.ID, "token": first.Token, // to remove it again
	}, "", "  "))
	must(0, os.WriteFile(os.Args[1], out, 0o600))
	fmt.Println("written")
}
