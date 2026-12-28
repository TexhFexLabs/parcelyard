package server

import (
	"strings"

	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

// Templates for the common proxies. All of them do the same: pass on every size, say who the visitor is, prove with a
// secret that the request came through them, and on the name of the administration ask for a certificate and name it.
// Tests in this package start the real programs with them, see proxies_test.go.

var proxyKinds = []string{"caddy", "nginx", "traefik"}

const caddyTemplate = `# Caddyfile
{SHARE} {
	reverse_proxy {TARGET} {
		header_up X-Parcelyard-Proxy "{SECRET}"
		header_up X-Real-IP {remote_host}
		header_up -X-Parcelyard-Device
		header_up -X-Parcelyard-Device-Cert
		header_up -X-Forwarded-Tls-Client-Cert
	}
}
`

const caddyDevices = `
{ADMIN} {
	tls {
		client_auth {
			mode verify_if_given
			trust_pool inline {
				trust_der {CA_DER}
			}
		}
	}
	reverse_proxy {TARGET} {
		header_up X-Parcelyard-Proxy "{SECRET}"
		header_up X-Real-IP {remote_host}
		header_up X-Parcelyard-Device {tls_client_fingerprint}
		header_up -X-Parcelyard-Device-Cert
		header_up -X-Forwarded-Tls-Client-Cert
	}
}
`

const nginxTemplate = `# /etc/nginx/conf.d/parcelyard.conf
# Put your own certificates for https where it says so.
server {
	listen 443 ssl;
	http2 on;
	server_name {SHARE};
	ssl_certificate     /etc/nginx/certs/{SHARE}.pem;
	ssl_certificate_key /etc/nginx/certs/{SHARE}.key;

	client_max_body_size 0;
	location / {
		proxy_pass http://{TARGET};
		proxy_http_version 1.1;
		proxy_buffering off;
		proxy_request_buffering off;
		proxy_read_timeout 1h;
		proxy_send_timeout 1h;
		proxy_set_header Host $host;
		proxy_set_header X-Real-IP $remote_addr;
		proxy_set_header X-Parcelyard-Proxy "{SECRET}";
		proxy_set_header X-Parcelyard-Device "";
		proxy_set_header X-Parcelyard-Device-Cert "";
		proxy_set_header X-Forwarded-Tls-Client-Cert "";
	}
}
`

const nginxDevices = `
# Save the certificate at the end of this file as /etc/nginx/certs/parcelyard-devices.pem
server {
	listen 443 ssl;
	http2 on;
	server_name {ADMIN};
	ssl_certificate     /etc/nginx/certs/{ADMIN}.pem;
	ssl_certificate_key /etc/nginx/certs/{ADMIN}.key;
	ssl_client_certificate /etc/nginx/certs/parcelyard-devices.pem;
	ssl_verify_client optional;

	client_max_body_size 0;
	location / {
		proxy_pass http://{TARGET};
		proxy_http_version 1.1;
		proxy_buffering off;
		proxy_request_buffering off;
		proxy_read_timeout 1h;
		proxy_send_timeout 1h;
		proxy_set_header Host $host;
		proxy_set_header X-Real-IP $remote_addr;
		proxy_set_header X-Parcelyard-Proxy "{SECRET}";
		proxy_set_header X-Parcelyard-Device "";
		proxy_set_header X-Parcelyard-Device-Cert $ssl_client_escaped_cert;
		proxy_set_header X-Forwarded-Tls-Client-Cert "";
	}
}

# parcelyard-devices.pem:
{CA_COMMENT}`

const traefikTemplate = `# Dynamic configuration, for example /etc/traefik/dynamic/parcelyard.yaml
# "websecure" and "letsencrypt" are the usual names, change them if yours differ.
http:
  routers:
    parcelyard:
      rule: Host(` + "`{SHARE}`" + `)
      entryPoints: [websecure]
      service: parcelyard
      middlewares: [parcelyard]
      tls: {certResolver: letsencrypt}
{ADMIN_ROUTER}  middlewares:
    parcelyard:
      headers:
        customRequestHeaders:
          X-Parcelyard-Proxy: "{SECRET}"
          X-Parcelyard-Device: ""
          X-Parcelyard-Device-Cert: ""
          X-Forwarded-Tls-Client-Cert: ""
{ADMIN_MIDDLEWARE}  services:
    parcelyard:
      loadBalancer:
        servers:
          - url: http://{TARGET}
{ADMIN_TLS}`

const traefikRouter = `    parcelyard-admin:
      rule: Host(` + "`{ADMIN}`" + `)
      entryPoints: [websecure]
      service: parcelyard
      # In this order: first take away what a visitor sends, then add the real certificate.
      middlewares: [parcelyard, parcelyard-device]
      tls: {certResolver: letsencrypt, options: parcelyard}
`

const traefikMiddleware = `    parcelyard-device:
      passTLSClientCert:
        pem: true
`

const traefikTLS = `tls:
  options:
    parcelyard:
      clientAuth:
        clientAuthType: VerifyClientCertIfGiven
        caFiles:
          - |
{CA_INDENT}
`

// proxyTemplate fills in one of them. target is where the proxy reaches us.
func proxyTemplate(kind, target string, c settings.Settings) string {
	devices := c.Guard == settings.Devices && c.CA != nil
	var out string
	switch kind {
	case "caddy":
		if out = caddyTemplate; devices {
			out += caddyDevices
		}
	case "nginx":
		if out = nginxTemplate; devices {
			out += nginxDevices
		}
	case "traefik":
		out = traefikTemplate
		add := map[string]string{"{ADMIN_ROUTER}": "", "{ADMIN_MIDDLEWARE}": "", "{ADMIN_TLS}": ""}
		if devices {
			add = map[string]string{"{ADMIN_ROUTER}": traefikRouter, "{ADMIN_MIDDLEWARE}": traefikMiddleware, "{ADMIN_TLS}": traefikTLS}
		}
		for k, v := range add {
			out = strings.ReplaceAll(out, k, v)
		}
	}
	ca, der := "", ""
	if c.CA != nil {
		ca = strings.TrimSpace(c.CA.Cert)
		lines := strings.Split(ca, "\n")
		der = strings.Join(lines[1:len(lines)-1], "")
	}
	before := func(mark string) string { return mark + strings.ReplaceAll(ca, "\n", "\n"+mark) }
	return strings.NewReplacer("{SHARE}", c.ShareHost, "{ADMIN}", c.AdminHost, "{TARGET}", target, "{SECRET}", c.Proxy.Secret,
		"{CA_DER}", der, "{CA_COMMENT}", before("# ")+"\n", "{CA_INDENT}", before("            ")).Replace(out)
}
