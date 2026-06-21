package browser

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Plan9-Archive/libauth"
	"github.com/psilva261/go-libtab"
	log "github.com/psilva261/mycel/logger"
	"golang.org/x/crypto/argon2"
	"golang.org/x/net/publicsuffix"
)

type LibtabCookieJar struct {
	mu       sync.Mutex
	filePath string
	key      []byte
	memJar   *cookiejar.Jar
}

func NewLibtabCookieJar(filePath string, key []byte) (*LibtabCookieJar, error) {
	memJar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, err
	}

	jar := &LibtabCookieJar{
		filePath: filePath,
		key:      key,
		memJar:   memJar,
	}

	if err := jar.load(); err != nil {
		log.Errorf("LibtabCookieJar: load failed: %v", err)
	}
	return jar, nil
}

func (jar *LibtabCookieJar) load() error {
	table, err := libtab.Open(jar.filePath)
	if err != nil {
		// If file doesn't exist, just return
		return nil
	}

	now := time.Now()
	for _, r := range table.Rows {
		domain := r.Values["domain"]
		path := r.Values["path"]
		name := r.Values["name"]
		encVal := r.Values["value"]
		expiresStr := r.Values["expires"]
		secure := r.Values["secure"] == "true"
		httpOnly := r.Values["httponly"] == "true"

		if domain == "" || name == "" || encVal == "" {
			continue
		}

		var expires time.Time
		if expiresStr != "" {
			if parsed, err := time.Parse(time.RFC3339, expiresStr); err == nil {
				if parsed.Before(now) {
					continue
				}
				expires = parsed
			}
		}

		valBytes, err := libtab.DecryptBody(encVal, jar.key)
		if err != nil {
			log.Errorf("LibtabCookieJar: decrypt failed for %s:%s: %v", domain, name, err)
			continue
		}

		cookie := &http.Cookie{
			Name:     name,
			Value:    string(valBytes),
			Domain:   domain,
			Path:     path,
			Expires:  expires,
			Secure:   secure,
			HttpOnly: httpOnly,
		}

		scheme := "http"
		if secure {
			scheme = "https"
		}
		host := domain
		if strings.HasPrefix(host, ".") {
			host = host[1:]
		}
		u := &url.URL{
			Scheme: scheme,
			Host:   host,
			Path:   path,
		}
		jar.memJar.SetCookies(u, []*http.Cookie{cookie})
	}
	return nil
}

func (jar *LibtabCookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	jar.mu.Lock()
	defer jar.mu.Unlock()

	jar.memJar.SetCookies(u, cookies)

	table, err := libtab.Open(jar.filePath)
	if err != nil {
		cols := []libtab.Column{
			{Name: "domain"},
			{Name: "path"},
			{Name: "name"},
			{Name: "value", Type: "ENCRYPTED"},
			{Name: "expires"},
			{Name: "secure"},
			{Name: "httponly"},
		}
		table = libtab.Create(jar.filePath, "cookies", cols)
	}

	now := time.Now()
	for _, cookie := range cookies {
		if !cookie.Expires.IsZero() && cookie.Expires.Before(now) {
			continue
		}

		encVal, err := libtab.EncryptBody([]byte(cookie.Value), jar.key)
		if err != nil {
			log.Errorf("LibtabCookieJar: encrypt failed for %s: %v", cookie.Name, err)
			continue
		}

		// Clean old matching cookie row
		var remainingRows []*libtab.Row
		for _, r := range table.Rows {
			// In case the Domain is blank on incoming cookie, fallback to host from u
			cookieDomain := cookie.Domain
			if cookieDomain == "" {
				cookieDomain = u.Host
			}
			cookiePath := cookie.Path
			if cookiePath == "" {
				cookiePath = "/"
			}
			if r.Values["domain"] == cookieDomain && r.Values["name"] == cookie.Name && r.Values["path"] == cookiePath {
				continue
			}
			remainingRows = append(remainingRows, r)
		}
		table.Rows = remainingRows

		cookieDomain := cookie.Domain
		if cookieDomain == "" {
			cookieDomain = u.Host
		}
		cookiePath := cookie.Path
		if cookiePath == "" {
			cookiePath = "/"
		}

		expiresStr := ""
		if !cookie.Expires.IsZero() {
			expiresStr = cookie.Expires.Format(time.RFC3339)
		}

		_, _ = table.AddRow(map[string]string{
			"domain":   cookieDomain,
			"path":     cookiePath,
			"name":     cookie.Name,
			"value":    encVal,
			"expires":  expiresStr,
			"secure":   fmt.Sprintf("%t", cookie.Secure),
			"httponly": fmt.Sprintf("%t", cookie.HttpOnly),
		})
	}

	// Periodic cleanup of expired cookies
	var unexpiredRows []*libtab.Row
	for _, r := range table.Rows {
		expStr := r.Values["expires"]
		if expStr != "" {
			if exp, err := time.Parse(time.RFC3339, expStr); err == nil && exp.Before(now) {
				continue
			}
		}
		unexpiredRows = append(unexpiredRows, r)
	}
	table.Rows = unexpiredRows

	if err := table.Commit(); err != nil {
		log.Errorf("LibtabCookieJar: commit failed: %v", err)
	}
}

func (jar *LibtabCookieJar) Cookies(u *url.URL) []*http.Cookie {
	return jar.memJar.Cookies(u)
}

func getOrCreateCookieKey() ([]byte, error) {
	// 1. Try Factotum
	uk, err := libauth.Getuserpasswd("proto=pass service=mycel")
	if err == nil && uk.Password != "" {
		salt := []byte("mycel-factotum-salt-2026")
		// Derive 32-byte key from the secret using Argon2id
		derived := argon2.IDKey([]byte(uk.Password), salt, 3, 65536, 1, 32)
		return derived, nil
	}

	// 2. Fallback to local keyfile
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".mycel", "storage")
	_ = os.MkdirAll(dir, 0755)

	keyPath := filepath.Join(dir, "key.bin")
	if b, err := os.ReadFile(keyPath); err == nil {
		if len(b) == 32 {
			return b, nil
		}
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}

	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		return nil, err
	}
	return key, nil
}
