package main

import (
	"crypto/tls"
	"testing"
)

func TestNewWebhookServerOptions(t *testing.T) {
	tlsOpts := []func(*tls.Config){func(*tls.Config) {}}

	opts := newWebhookServerOptions(10250, "", "tls.crt", "tls.key", tlsOpts)
	if opts.Port != 10250 {
		t.Errorf("Port = %d, want 10250", opts.Port)
	}
	if len(opts.TLSOpts) != 1 {
		t.Errorf("TLSOpts has %d entries, want 1", len(opts.TLSOpts))
	}
	if opts.CertDir != "" || opts.CertName != "" || opts.KeyName != "" {
		t.Errorf("cert settings = %q/%q/%q, want empty without a cert path", opts.CertDir, opts.CertName, opts.KeyName)
	}

	opts = newWebhookServerOptions(9443, "/etc/webhook-certs", "cert.pem", "key.pem", nil)
	if opts.Port != 9443 {
		t.Errorf("Port = %d, want 9443", opts.Port)
	}
	if opts.CertDir != "/etc/webhook-certs" || opts.CertName != "cert.pem" || opts.KeyName != "key.pem" {
		t.Errorf("cert settings = %q/%q/%q, want /etc/webhook-certs/cert.pem/key.pem",
			opts.CertDir, opts.CertName, opts.KeyName)
	}
}
