package veeamspc

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"strings"
)

func (c *Client) tlsConfig() *tls.Config { return c.tlsCfg }

func (c *Client) tlsConf() *tls.Config {
	if c.tlsCfg == nil {
		c.tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return c.tlsCfg
}

// WithInsecureSkipVerify disables certificate and host name verification, for
// a console with a self-signed certificate you cannot otherwise trust. It
// exposes every request, including the credentials, to anyone who can
// intercept the connection. Prefer WithRootCAs or WithPinnedCertSHA256.
func WithInsecureSkipVerify() Option {
	return func(c *Client) { c.tlsConf().InsecureSkipVerify = true } //nolint:gosec // explicit opt-in
}

// WithRootCAs trusts the PEM-encoded certificate(s) in addition to the system
// roots, for example the console's self-signed certificate or your private CA.
// Normal verification, including the host name, still applies.
func WithRootCAs(pemCerts []byte) Option {
	return func(c *Client) {
		cfg := c.tlsConf()
		pool := cfg.RootCAs
		if pool == nil {
			pool, _ = x509.SystemCertPool()
			if pool == nil {
				pool = x509.NewCertPool()
			}
		}
		if !pool.AppendCertsFromPEM(pemCerts) {
			c.fail(errors.New("veeamspc: no certificate found in PEM data"))
			return
		}
		cfg.RootCAs = pool
	}
}

// WithPinnedCertSHA256 accepts only a server whose leaf certificate has this
// SHA-256 fingerprint (hex, colons and case ignored). It works for self-signed
// certificates and does not check the host name or the chain: the pin is the
// trust decision. Get the fingerprint out of band, not from the same
// connection you are about to trust.
func WithPinnedCertSHA256(fingerprint string) Option {
	return func(c *Client) {
		want, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(fingerprint), ":", ""))
		if err != nil || len(want) != sha256.Size {
			c.fail(errors.New("veeamspc: pinned fingerprint must be 32 bytes of hex"))
			return
		}
		cfg := c.tlsConf()
		cfg.InsecureSkipVerify = true //nolint:gosec // replaced by the pin check below
		cfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("veeamspc: server sent no certificate")
			}
			sum := sha256.Sum256(raw[0])
			if subtle.ConstantTimeCompare(sum[:], want) != 1 {
				return errors.New("veeamspc: server certificate does not match the pinned fingerprint")
			}
			return nil
		}
	}
}
