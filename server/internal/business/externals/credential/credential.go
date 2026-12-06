// Package credential implements credentials for external HTTP tools. Network policy and credential
// storage are handled by the caller.
package credential

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

const maxPEMBytes = 256 << 10

var bearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func ValidateBasic(username, password string) error {
	if username == "" || strings.ContainsRune(username, ':') ||
		strings.ContainsFunc(username, unicode.IsControl) || strings.ContainsFunc(password, unicode.IsControl) {
		return errors.New("enter a Basic username without a colon and credentials without control characters")
	}
	return nil
}

func ApplyBasic(req *http.Request, username, password string) error {
	if err := ValidateBasic(username, password); err != nil {
		return err
	}
	req.SetBasicAuth(username, password)
	return nil
}

func ValidateBearer(token string) error {
	if token == "" || len(token) > maxTokenResponse || !bearerToken.MatchString(token) {
		return errors.New("enter a valid Bearer token")
	}
	return nil
}

func ApplyBearer(req *http.Request, token string) error {
	if err := ValidateBearer(token); err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return nil
}

func ValidateMTLS(certPEM, keyPEM, caPEM string) error {
	_, _, err := ParseMTLS(certPEM, keyPEM, caPEM)
	return err
}

// ParseMTLS returns the client certificate and the optional replacement root pool. A nil pool
// keeps the system roots. Trust never depends on the server's certificate from a previous request.
func ParseMTLS(certPEM, keyPEM, caPEM string) (*tls.Certificate, *x509.CertPool, error) {
	if len(certPEM) > maxPEMBytes || len(keyPEM) > maxPEMBytes || len(caPEM) > maxPEMBytes {
		return nil, nil, errors.New("client certificate, private key or CA bundle exceeds the size limit")
	}
	if _, err := parseCertificates(certPEM); err != nil {
		return nil, nil, errors.New("enter a PEM client certificate and its certificate chain")
	}
	key := strings.TrimSpace(keyPEM)
	block, rest := pem.Decode([]byte(key))
	if !strings.HasPrefix(key, "-----BEGIN ") || block == nil || !strings.HasSuffix(block.Type, "PRIVATE KEY") || len(strings.TrimSpace(string(rest))) != 0 {
		return nil, nil, errors.New("enter one unencrypted PEM private key")
	}
	cert, err := tls.X509KeyPair([]byte(certPEM), []byte(key))
	if err != nil {
		return nil, nil, errors.New("the client certificate and its private key do not match")
	}
	if strings.TrimSpace(caPEM) == "" {
		return &cert, nil, nil
	}
	authorities, err := parseCertificates(caPEM)
	if err != nil {
		return nil, nil, errors.New("enter a PEM CA certificate bundle")
	}
	roots := x509.NewCertPool()
	for _, authority := range authorities {
		if !authority.IsCA {
			return nil, nil, errors.New("the CA bundle contains a certificate without CA usage")
		}
		roots.AddCert(authority)
	}
	return &cert, roots, nil
}

func parseCertificates(bundle string) ([]*x509.Certificate, error) {
	const begin = "-----BEGIN CERTIFICATE-----"
	const end = "-----END CERTIFICATE-----"
	rest := strings.TrimSpace(bundle)
	var certificates []*x509.Certificate
	for rest != "" {
		if !strings.HasPrefix(rest, begin) {
			return nil, errors.New("invalid certificate PEM")
		}
		closing := strings.Index(rest[len(begin):], end)
		if closing < 0 {
			return nil, errors.New("invalid certificate PEM")
		}
		closing += len(begin) + len(end)
		block, _ := pem.Decode([]byte(rest[:closing]))
		if block == nil || block.Type != "CERTIFICATE" {
			return nil, errors.New("invalid certificate PEM")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, errors.New("invalid X.509 certificate")
		}
		certificates = append(certificates, cert)
		rest = strings.TrimSpace(rest[closing:])
	}
	if len(certificates) == 0 {
		return nil, errors.New("missing certificate")
	}
	return certificates, nil
}
