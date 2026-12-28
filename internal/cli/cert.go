package cli

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A client certificate opens the way through Cloudflare to the management. It comes on top of the API key.

// roots replaces the authorities of the system in tests.
var roots *x509.CertPool

// useCert reads certificate and key from their files. Without a key of its own the certificate file has to hold both.
func (l *Login) useCert() error {
	if l.Cert == "" {
		if l.CertKey != "" {
			return errors.New("the certificate for the key is missing")
		}
		return nil
	}
	if l.CertKey == "" {
		l.CertKey = l.Cert
	}
	cert, err := os.ReadFile(l.Cert)
	if err != nil {
		return fmt.Errorf("certificate: %w", err)
	}
	key, err := os.ReadFile(l.CertKey)
	if err != nil {
		return fmt.Errorf("key of the certificate: %w", err)
	}
	if strings.Contains(string(key), "ENCRYPTED") {
		return errors.New("the key of the certificate is protected by a password. Parcelyard needs it without: openssl pkey -in x.key -out open.key")
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		// The reason names the kind of mistake, never the content.
		return fmt.Errorf("certificate and key do not match: %w", err)
	}
	if end := pair.Leaf.NotAfter; time.Now().After(end) {
		return fmt.Errorf("the certificate expired on %s. Run \"parcelyard login\" again with a new one", end.Format("2006-01-02"))
	}
	l.pair, l.certPEM, l.keyPEM = &pair, cert, key
	return nil
}

// keepCert copies both next to the saved login, so the originals may go.
func (l *Login) keepCert(dir string) error {
	if l.pair == nil {
		return nil
	}
	cert, key := filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key")
	if err := errors.Join(writeSecret(cert, l.certPEM), writeSecret(key, l.keyPEM)); err != nil {
		return err
	}
	l.Cert, l.CertKey = cert, key
	return nil
}

// writeSecret replaces a file in one go. Only the user can read it, also if an older one was open to others.
func writeSecret(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-") // has the mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (l *Login) transport() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = lanesMax
	t.TLSClientConfig = &tls.Config{RootCAs: roots}
	if l.pair != nil {
		// Not the list Certificates: that would leave ours out if the server names other issuers, and nobody would say why.
		t.TLSClientConfig.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return l.pair, nil }
	}
	return t
}
