package web

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"math"
	"time"
)

// TLSInfo is the certificate the panel is serving, as the Settings page shows it.
type TLSInfo struct {
	Subject    string   `json:"subject"`
	Issuer     string   `json:"issuer"`
	Names      []string `json:"names"`
	NotBefore  int64    `json:"not_before"`
	NotAfter   int64    `json:"not_after"`
	DaysLeft   int      `json:"days_left"`
	SelfSigned bool     `json:"self_signed"`
}

// TLSControl lets the web layer read the active certificate and reload the
// configured cert/key pair (the same work SIGHUP does).
type TLSControl struct {
	Info   func() (TLSInfo, error)
	Reload func() error
}

// TLSInfoFromCertificate parses the leaf of a loaded certificate.
func TLSInfoFromCertificate(cert *tls.Certificate) (TLSInfo, error) {
	if cert == nil || len(cert.Certificate) == 0 {
		return TLSInfo{}, errors.New("no certificate loaded")
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return TLSInfo{}, err
	}
	days := int(math.Floor(time.Until(leaf.NotAfter).Hours() / 24))
	names := nonNil(leaf.DNSNames)
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	return TLSInfo{
		Subject:    leaf.Subject.String(),
		Issuer:     leaf.Issuer.String(),
		Names:      names,
		NotBefore:  leaf.NotBefore.Unix(),
		NotAfter:   leaf.NotAfter.Unix(),
		DaysLeft:   days,
		SelfSigned: bytes.Equal(leaf.RawIssuer, leaf.RawSubject),
	}, nil
}
