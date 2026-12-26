package xhttp

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	stdtls "crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-box/common/tls"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
)

func echKey(t *testing.T, id byte) (config []byte, key *ecdh.PrivateKey) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public := key.PublicKey().Bytes()
	body := append([]byte{id, 0, 0x20, 0, byte(len(public))}, public...)
	body = append(body, 0, 4, 0, 1, 0, 1, 0, 10)
	body = append(append(body, "public.cdn"...), 0, 0)
	return append(binary.BigEndian.AppendUint16([]byte{0xfe, 0x0d}, uint16(len(body))), body...), key
}

func list(config []byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(config))), config...)
}

// A new key counts only with a certificate for the public name of the old one. Else a filter on the way could hand us its
// own key and read the hidden name.
func TestNewKeyNeedsCertificate(t *testing.T) {
	signer, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cert := func(name string) ([]byte, []byte) {
		c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name}, IsCA: true, BasicConstraintsValid: true,
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, c, c, signer.Public(), signer)
		if err != nil {
			t.Fatal(err)
		}
		return der, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	good, goodPEM := cert("public.cdn")
	other, otherPEM := cert("other.name")
	old, _ := echKey(t, 1)
	fresh, private := echKey(t, 2)
	for _, c := range []struct {
		name          string
		cert, trusted []byte
		accepted      bool
	}{{"the CDN", good, goodPEM, true}, {"nobody trusts it", good, otherPEM, false}, {"wrong name", other, otherPEM, false}} {
		door, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		client, err := net.Dial("tcp", door.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		server, _ := door.Accept()
		door.Close()
		go stdtls.Server(server, &stdtls.Config{MinVersion: stdtls.VersionTLS13, Certificates: []stdtls.Certificate{{Certificate: [][]byte{c.cert}, PrivateKey: signer}},
			EncryptedClientHelloKeys: []stdtls.EncryptedClientHelloKey{{Config: fresh, PrivateKey: private.Bytes(), SendAsRetry: true}}}).Handshake()
		config, err := tls.NewClientWithOptions(tls.ClientOptions{Context: context.Background(), Logger: log.NewNOPFactory().Logger(), ServerAddress: "secret.site", Options: option.OutboundTLSOptions{
			Enabled: true, ServerName: "secret.site", Certificate: []string{string(c.trusted)}, UTLS: &option.OutboundUTLSOptions{Enabled: true, Fingerprint: "chrome"},
			ECH: &option.OutboundECHOptions{Enabled: true, Config: strings.Split(string(pem.EncodeToMemory(&pem.Block{Type: "ECH CONFIGS", Bytes: list(old)})), "\n")}}})
		if err != nil {
			t.Fatal(err)
		}
		conn, key, err := tls.ECHHandshake(context.Background(), client, config)
		if conn != nil || err == nil {
			t.Fatalf("%s: connected with the old key", c.name)
		}
		if c.accepted != bytes.Equal(key, list(fresh)) || !c.accepted && key != nil {
			t.Errorf("%s: new key %v, %v", c.name, key != nil, err)
		}
		client.Close()
		server.Close()
	}
}
