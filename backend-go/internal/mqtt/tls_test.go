package mqtt

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pavlo-v-chernykh/keystore-go/v4"
	"software.sslmate.com/src/go-pkcs12"

	"github.com/tess1o/geopulse/backend-go/internal/config"
)

const storePassword = "changeit"

// newCertificate makes one for the broker or for this client. It is its own issuer.
func newCertificate(t *testing.T, name string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

// stores writes what to trust and the key of the client, as Java does in the format.
func stores(t *testing.T, format string, trusted, own tls.Certificate) (trust, key config.KeyStore) {
	t.Helper()
	var trustData, keyData []byte
	var err1, err2 error
	if format == "JKS" {
		pkcs8, err := x509.MarshalPKCS8PrivateKey(own.PrivateKey)
		if err != nil {
			t.Fatal(err)
		}
		certificate := func(c tls.Certificate) keystore.Certificate {
			return keystore.Certificate{Type: "X509", Content: c.Certificate[0]}
		}
		s1, s2, out1, out2 := keystore.New(), keystore.New(), bytes.Buffer{}, bytes.Buffer{}
		if err := s1.SetTrustedCertificateEntry("broker", keystore.TrustedCertificateEntry{CreationTime: time.Now(), Certificate: certificate(trusted)}); err != nil {
			t.Fatal(err)
		}
		entry := keystore.PrivateKeyEntry{CreationTime: time.Now(), PrivateKey: pkcs8, CertificateChain: []keystore.Certificate{certificate(own)}}
		if err := s2.SetPrivateKeyEntry("client", entry, []byte(storePassword)); err != nil {
			t.Fatal(err)
		}
		err1, err2 = s1.Store(&out1, []byte(storePassword)), s2.Store(&out2, []byte(storePassword))
		trustData, keyData = out1.Bytes(), out2.Bytes()
	} else {
		trustData, err1 = pkcs12.Modern.EncodeTrustStore([]*x509.Certificate{trusted.Leaf}, storePassword)
		keyData, err2 = pkcs12.Modern.Encode(own.PrivateKey, own.Leaf, nil, storePassword)
	}
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	save := func(name string, data []byte) config.KeyStore {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return config.KeyStore{Path: path, Password: storePassword, Type: format}
	}
	return save("trust", trustData), save("key", keyData)
}

// handshake connects to a broker with a certificate that wants to see the one of the client.
func handshake(t *testing.T, server, client tls.Certificate, cfg *tls.Config) error {
	t.Helper()
	known := x509.NewCertPool()
	known.AddCert(client.Leaf)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{server}, ClientCAs: known, ClientAuth: tls.RequireAndVerifyClientCert})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		if c, err := listener.Accept(); err == nil {
			c.Write([]byte("x")) // does the handshake
			c.Close()
		}
	}()
	c, err := tls.Dial("tcp", listener.Addr().String(), cfg)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.Read(make([]byte, 1)) // with TLS 1.3 the server refuses a client only now
	return err
}

func TestStoresOfJava(t *testing.T) {
	broker, client, stranger := newCertificate(t, "broker.example"), newCertificate(t, "client"), newCertificate(t, "broker.example")
	for _, format := range []string{"PKCS12", "JKS"} {
		trust, key := stores(t, format, broker, client)
		for name, c := range map[string]struct {
			server       tls.Certificate
			host         string
			skipHostname bool
			ok           bool
		}{
			"the right broker":                  {broker, "broker.example", false, true},
			"another name":                      {broker, "10.0.0.1", false, false},
			"another name that may differ":      {broker, "10.0.0.1", true, true},
			"a certificate that is not trusted": {stranger, "broker.example", false, false},
			"not trusted under another name":    {stranger, "10.0.0.1", true, false},
		} {
			cfg, err := tlsConfig(config.MQTT{Host: c.host, TLS: config.MQTTTLS{Enabled: true, Protocol: "TLSv1.2", TrustStore: trust, KeyStore: key, SkipHostname: c.skipHostname}})
			if err != nil {
				t.Fatalf("%s: %v", format, err)
			}
			if err := handshake(t, c.server, client, cfg); (err == nil) != c.ok {
				t.Errorf("%s, %s: %v", format, name, err)
			}
		}
		trust.Password = "wrong"
		if _, err := tlsConfig(config.MQTT{Host: "x", TLS: config.MQTTTLS{Enabled: true, TrustStore: trust}}); err == nil {
			t.Errorf("%s: a wrong password was accepted", format)
		}
	}
	if _, err := tlsConfig(config.MQTT{Host: "x", TLS: config.MQTTTLS{Enabled: true, KeyStore: config.KeyStore{Path: "/nowhere"}}}); err == nil {
		t.Error("a file that does not exist was accepted")
	}
}
