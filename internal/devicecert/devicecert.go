// Package devicecert makes the client certificates for devices and packs them the way each system can install them.
package devicecert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"html"
	"math/big"
	"strings"
	"time"

	"software.sslmate.com/src/go-pkcs12"

	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

// Days is how long a certificate is valid. What ends the access of a device is the list of devices, not this.
const Days = 1825

func newKey() (*ecdsa.PrivateKey, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	return key, block("PRIVATE KEY", der), err
}

func block(kind string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
}

func serial() *big.Int {
	b := make([]byte, 16)
	rand.Read(b)
	b[0] &= 0x7f
	return new(big.Int).SetBytes(b)
}

// NewCA makes the authority for devices behind a proxy of the owner. The proxy only gets the certificate, never the key.
func NewCA() (*settings.Pair, error) {
	key, keyPEM, err := newKey()
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: "Parcelyard devices"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(20, 0, 0),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return &settings.Pair{Cert: block("CERTIFICATE", der), Key: keyPEM}, nil
}

// Issue signs a certificate for one device.
func Issue(ca *settings.Pair, name string) (settings.Pair, error) {
	var none settings.Pair
	parent, signer, err := read(*ca)
	if err != nil {
		return none, err
	}
	key, keyPEM, err := newKey()
	if err != nil {
		return none, err
	}
	t := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: "parcelyard-" + Plain(name)},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(0, 0, Days),
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, t, parent, key.Public(), signer)
	if err != nil {
		return none, err
	}
	return settings.Pair{Cert: block("CERTIFICATE", der), Key: keyPEM}, nil
}

// Request makes a key and the request for a certificate that somebody else signs, here Cloudflare.
func Request(name string) (csr, key string, err error) {
	k, keyPEM, err := newKey()
	if err != nil {
		return "", "", err
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "parcelyard-" + Plain(name)}}, k)
	return block("CERTIFICATE REQUEST", der), keyPEM, err
}

// Plain leaves only what is harmless in a name inside a certificate.
func Plain(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
		if b.Len() >= 40 {
			break
		}
	}
	if s := strings.Trim(b.String(), "-"); s != "" {
		return s
	}
	return "device"
}

func read(p settings.Pair) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	c, _ := pem.Decode([]byte(p.Cert))
	k, _ := pem.Decode([]byte(p.Key))
	if c == nil || k == nil {
		return nil, nil, errors.New("certificate or key is damaged")
	}
	cert, err := x509.ParseCertificate(c.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, err := x509.ParsePKCS8PrivateKey(k.Bytes)
	if err != nil {
		return nil, nil, err
	}
	ec, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, nil, errors.New("not a key of ours")
	}
	return cert, ec, nil
}

// Print is the SHA-256 of a certificate, how Cloudflare and Caddy name it too.
func Print(certPEM string) (string, error) {
	b, _ := pem.Decode([]byte(certPEM))
	if b == nil {
		return "", errors.New("not a certificate")
	}
	if _, err := x509.ParseCertificate(b.Bytes); err != nil {
		return "", err
	}
	sum := sha256.Sum256(b.Bytes)
	return hex.EncodeToString(sum[:]), nil
}

// P12 packs both for installing. macOS refuses every modern encryption and claims the password were wrong, so this is the
// old one, with many rounds. That is why the file is only handed out over https, after the password and for a short time.
func P12(p settings.Pair, password string) ([]byte, error) {
	cert, key, err := read(p)
	if err != nil {
		return nil, err
	}
	return pkcs12.LegacyDES.WithIterations(100_000).Encode(key, cert, nil, password)
}

// Profile is what iPhones, iPads and Macs install. It does not contain the password, so the device asks for it.
func Profile(p12 []byte, device, host string) []byte {
	id := func() string {
		b := make([]byte, 16)
		rand.Read(b)
		return strings.ToUpper(fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]))
	}
	e := html.EscapeString
	inner := id()
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>PayloadType</key><string>Configuration</string>
<key>PayloadVersion</key><integer>1</integer>
<key>PayloadScope</key><string>User</string>
<key>PayloadIdentifier</key><string>dev.parcelyard.device.` + strings.ToLower(inner) + `</string>
<key>PayloadUUID</key><string>` + id() + `</string>
<key>PayloadDisplayName</key><string>Parcelyard ` + e(device) + `</string>
<key>PayloadDescription</key><string>Lets this device reach ` + e(host) + `.</string>
<key>PayloadContent</key><array><dict>
<key>PayloadType</key><string>com.apple.security.pkcs12</string>
<key>PayloadVersion</key><integer>1</integer>
<key>PayloadIdentifier</key><string>dev.parcelyard.device.` + strings.ToLower(inner) + `.p12</string>
<key>PayloadUUID</key><string>` + inner + `</string>
<key>PayloadDisplayName</key><string>parcelyard-` + e(Plain(device)) + `</string>
<key>PayloadCertificateFileName</key><string>parcelyard.p12</string>
<key>PayloadContent</key><data>` + base64.StdEncoding.EncodeToString(p12) + `</data>
</dict></array>
</dict></plist>
`)
}
