package mycel

import (
	"bytes"
	"context"
	"io/ioutil"
	"mime"
	"net/url"
	"strings"

	log "github.com/psilva261/mycel/logger"
	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
)

type Fetcher interface {
	Ctx() context.Context
	Origin() *url.URL

	// LinkedUrl relative to current page
	LinkedUrl(string) (*url.URL, error)

	Get(*url.URL) ([]byte, ContentType, error)
	Fetch(method string, u *url.URL, body []byte, headers map[string]string) (buf []byte, contentType ContentType, status int, statusText string, err error)
	Cookie() string
	SetCookie(string)

	OpenWindow(url string) (Fetcher, error)
	Navigate(url string)
	PostMessage(msg interface{}, origin string)
	SetOpener(Fetcher)
	GetOpener() Fetcher
	Close() error
}

type ContentType struct {
	MediaType string
	Params    map[string]string
}

// NewContentType based on mime type string and url including file extension as fallback
func NewContentType(s string, u *url.URL) (c ContentType, err error) {
	if s == "" && u != nil && strings.Contains(u.String(), ".") {
		l := strings.Split(u.String(), ".")
		ext := strings.ToLower(l[len(l)-1])
		switch ext {
		case "jpg":
			return NewContentType("image/jpeg", u)
		case "png":
			return NewContentType("image/png", u)
		case "gif":
			return NewContentType("image/gif", u)
		case "svg":
			return NewContentType("image/svg+xml", u)
		case "html", "htm":
			return NewContentType("text/html", u)
		case "css":
			return NewContentType("text/css", u)
		case "js", "mjs":
			return NewContentType("application/javascript", u)
		default:
			return ContentType{}, nil
		}
	}
	var cStr string
	cStr, c.Params, err = mime.ParseMediaType(s)
	if err == nil {
		c.MediaType = cStr
	} else {
		// fallback for malformed or missing Content-Type header
		c.MediaType = s
		if c.Params == nil {
			c.Params = make(map[string]string)
		}
		err = nil
	}
	return
}

func (c ContentType) IsEmpty() bool {
	return c.MediaType == ""
}

func (c ContentType) IsHTML() bool {
	return c.MediaType == "text/html"
}

func (c ContentType) IsCSS() bool {
	mt := strings.ToLower(c.MediaType)
	return mt == "text/css"
}

func (c ContentType) IsJS() bool {
	for _, t := range []string{
		"application/javascript",
		"application/ecmascript",
		"text/javascript",
		"text/ecmascript",
		"application/x-javascript",
		"text/x-javascript",
	} {
		if t == c.MediaType {
			return true
		}
	}
	return false
}

func (c ContentType) IsPlain() bool {
	return c.MediaType == "text/plain"
}

func (c ContentType) IsDownload() bool {
	return c.MediaType == "application/octet-stream" ||
		c.MediaType == "application/zip"
}

func (c ContentType) IsSvg() bool {
	return c.MediaType == "image/svg+xml"
}

func (c *ContentType) Charset() (cs string) {
	cs, ok := c.Params["charset"]
	if !ok {
		return "UTF-8"
	}
	return
}

func (c *ContentType) DetectEncoding(body []byte) {
	if _, ok := c.Params["charset"]; ok {
		return
	}
	_, name, certain := charset.DetermineEncoding(body, c.MediaType)
	if name != "" {
		if certain || name != "windows-1252" {
			c.Params["charset"] = name
		}
	}
}

func (c ContentType) Encoding() (e encoding.Encoding) {
	charset, ok := c.Params["charset"]
	if !ok || strings.EqualFold(charset, "utf8") || strings.EqualFold(charset, "utf-8") {
		return unicode.UTF8
	}
	e, err := htmlindex.Get(charset)
	if err != nil || e == nil {
		log.Errorf("encoding %v: %v", charset, err)
		return unicode.UTF8
	}
	return
}

func (c ContentType) Utf8(buf []byte) string {
	e := c.Encoding()

	if e == unicode.UTF8 {
		return string(buf)
	}

	r := bytes.NewReader(buf)
	cr := e.NewDecoder().Reader(r)

	updated, err := ioutil.ReadAll(cr)
	if err == nil {
		buf = updated
	} else {
		log.Errorf("utf8: unable to decode to %v: %v", e, err)
	}

	return string(buf)
}
