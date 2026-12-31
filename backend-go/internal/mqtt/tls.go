package mqtt

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/pavlo-v-chernykh/keystore-go/v4"
	"software.sslmate.com/src/go-pkcs12"

	"github.com/tess1o/geopulse/backend-go/internal/config"
)

func tlsConfig(cfg config.MQTT) (*tls.Config, error) {
	c := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	switch cfg.TLS.Protocol {
	case "TLSv1.3":
		c.MinVersion = tls.VersionTLS13
	case "TLSv1.1", "TLSv1":
		c.MinVersion = tls.VersionTLS10
	}
	if cfg.TLS.TrustStore.Path != "" {
		certificates, err := readTrustStore(cfg.TLS.TrustStore)
		if err != nil {
			return nil, fmt.Errorf("trust store: %w", err)
		}
		c.RootCAs = x509.NewCertPool()
		for _, certificate := range certificates {
			c.RootCAs.AddCert(certificate)
		}
	}
	if cfg.TLS.KeyStore.Path != "" {
		certificate, err := readKeyStore(cfg.TLS.KeyStore)
		if err != nil {
			return nil, fmt.Errorf("key store: %w", err)
		}
		c.Certificates = []tls.Certificate{certificate}
	}
	if cfg.TLS.SkipHostname {
		// The certificate must still be one that is trusted; only its name does not count.
		c.InsecureSkipVerify = true
		c.VerifyConnection = func(state tls.ConnectionState) error {
			intermediates := x509.NewCertPool()
			for _, certificate := range state.PeerCertificates[1:] {
				intermediates.AddCert(certificate)
			}
			_, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: c.RootCAs, Intermediates: intermediates})
			return err
		}
	}
	return c, nil
}

func isJKS(s config.KeyStore) bool { return strings.EqualFold(strings.TrimSpace(s.Type), "JKS") }

func readTrustStore(s config.KeyStore) ([]*x509.Certificate, error) {
	data, err := os.ReadFile(s.Path)
	if err != nil {
		return nil, err
	}
	if !isJKS(s) {
		return pkcs12.DecodeTrustStore(data, s.Password)
	}
	store, err := loadJKS(data, s.Password)
	if err != nil {
		return nil, err
	}
	var certificates []*x509.Certificate
	for _, alias := range store.Aliases() {
		if !store.IsTrustedCertificateEntry(alias) {
			continue
		}
		entry, err := store.GetTrustedCertificateEntry(alias)
		if err != nil {
			return nil, err
		}
		certificate, err := x509.ParseCertificate(entry.Certificate.Content)
		if err != nil {
			return nil, err
		}
		certificates = append(certificates, certificate)
	}
	return certificates, nil
}

func readKeyStore(s config.KeyStore) (c tls.Certificate, err error) {
	data, err := os.ReadFile(s.Path)
	if err != nil {
		return c, err
	}
	if !isJKS(s) {
		key, certificate, chain, err := pkcs12.DecodeChain(data, s.Password)
		if err != nil {
			return c, err
		}
		c.PrivateKey, c.Leaf, c.Certificate = key, certificate, [][]byte{certificate.Raw}
		for _, issuer := range chain {
			c.Certificate = append(c.Certificate, issuer.Raw)
		}
		return c, nil
	}
	store, err := loadJKS(data, s.Password)
	if err != nil {
		return c, err
	}
	for _, alias := range store.Aliases() {
		if !store.IsPrivateKeyEntry(alias) {
			continue
		}
		entry, err := store.GetPrivateKeyEntry(alias, []byte(s.Password))
		if err != nil {
			return c, err
		}
		if c.PrivateKey, err = x509.ParsePKCS8PrivateKey(entry.PrivateKey); err != nil {
			return c, err
		}
		for _, certificate := range entry.CertificateChain {
			c.Certificate = append(c.Certificate, certificate.Content)
		}
		return c, nil
	}
	return c, errors.New("there is no private key")
}

func loadJKS(data []byte, password string) (keystore.KeyStore, error) {
	store := keystore.New()
	return store, store.Load(bytes.NewReader(data), []byte(password))
}
