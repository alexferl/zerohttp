---
title: Real IP
weight: 250
---

Client IP extraction middleware. Reads forwarded addresses per [RFC 7239](https://www.rfc-editor.org/rfc/rfc7239.html).

## Usage

```go
// No proxies trusted: use r.RemoteAddr as-is.
app.Use(realip.New())
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `TrustedProxies` | [] (no proxies trusted) | TrustedProxies is a list of IP addresses or CIDR ranges of the proxies in front of the server. Forwarding headers (X-Forwarded-For, X-Real-IP, X-Forwarded, Forwarded) are only honored when the request's immediate peer (r.RemoteAddr) is one of these proxies. When empty, forwarding headers are ignored and the client IP is taken from r.RemoteAddr. Set this whenever the server runs behind a load balancer or reverse proxy. Example: []string{"10.0.0.0/8", "172.16.0.0/12", "127.0.0.1", "::1"} |
| `IPExtractor` | nil (uses TrustedProxies, or r.RemoteAddr when none are set) | IPExtractor function to extract real client IP. When set, it takes precedence over TrustedProxies. |
