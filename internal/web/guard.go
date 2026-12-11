package web

import (
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// guard protects the API from other web pages the owner's browser opens
// (D6). There is no login, so it checks where requests come from:
//
//   - The Host header must be an IP address, localhost, the Pi's hostname
//     or <hostname>.local. A page on another domain that points its own
//     name at the Pi's address (DNS rebinding) is turned away, since its
//     requests carry that other name.
//   - Requests that change something must come from a page served by
//     picontrol itself, when they say where they come from (Origin), and
//     must be JSON, which other sites can't send without a CORS preflight
//     that picontrol never answers.
//
// curl and other clients send no Origin header, and are allowed.
func guard(hostname string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowedHost(r.Host, hostname) {
			writeError(w, http.StatusMisdirectedRequest, "unknown host name "+r.Host+"; use the Pi's IP address or hostname")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, r.Host) {
				writeError(w, http.StatusForbidden, "requests from other sites are not allowed")
				return
			}
			mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mt != "application/json" && mt != "application/merge-patch+json" {
				writeError(w, http.StatusUnsupportedMediaType, "send Content-Type: application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// allowedHost reports whether host, a Host header with or without a port,
// names this machine without going through a DNS name picontrol doesn't
// know.
func allowedHost(host, hostname string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if host == "" {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	host = strings.ToLower(host)
	hostname = strings.ToLower(hostname)
	return host == "localhost" || (hostname != "" && (host == hostname || host == hostname+".local"))
}

// sameOrigin reports whether origin, such as "http://pi.local:8080", is the
// site at host.
func sameOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return strings.EqualFold(u.Host, host)
}
