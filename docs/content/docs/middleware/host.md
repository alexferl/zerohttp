---
title: Host Validation
weight: 160
---

Host header validation middleware for the [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) Host header.

## Usage

```go
// Allow specific hosts
app.Use(host.New(host.Config{
    AllowedHosts: []string{"example.com", "www.example.com"},
}))
```

## Configuration

| Field | Default | Description |
|---|---|---|
| `AllowedHosts` | [] | AllowedHosts is a list of allowed host values (e.g., "api.example.com", "example.com"). If empty, all hosts are allowed (no validation). |
| `AllowSubdomains` | false | AllowSubdomains allows any subdomain of the hosts in AllowedHosts. For example, if "example.com" is in AllowedHosts and AllowSubdomains is true, then "api.example.com", "www.example.com", etc. are all valid. |
| `StrictPort` | false | StrictPort requires the Host header to include a port if the server is running on a non-standard port (i.e., not 80 or 443). Requires Port to be set to the server's port. |
| `Port` | 0 | Port is the port the server is listening on (e.g., 8080). Used with StrictPort to validate the Host header includes the port. |
| `StatusCode` | 400 (Bad Request) | StatusCode is the HTTP status code returned for invalid hosts. |
| `Message` | "Invalid Host header" | Message is the error message returned for invalid hosts. |
| `ExcludedPaths` | [] | ExcludedPaths contains paths to skip host validation. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). Cannot be used with IncludedPaths - setting both will panic. |
| `IncludedPaths` | [] | IncludedPaths contains paths where host validation is explicitly applied. If set, host validation will only occur for paths matching these patterns. Supports exact matches, prefixes (ending with /), and wildcards (ending with *). If empty, host validation applies to all paths (subject to ExcludedPaths). Cannot be used with ExcludedPaths - setting both will panic. |
