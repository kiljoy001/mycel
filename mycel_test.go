package mycel

import (
	"testing"
)

func TestDetectEncoding(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        []byte
		wantCharset string
	}{
		{
			name:        "utf8-meta",
			contentType: "text/html",
			body:        []byte(`<html><head><meta charset="utf-8"></head></html>`),
			wantCharset: "utf-8",
		},
		{
			name:        "windows-1251-meta",
			contentType: "text/html",
			body:        []byte(`<html><head><meta http-equiv="Content-Type" content="text/html; charset=windows-1251"></head></html>`),
			wantCharset: "windows-1251",
		},
		{
			name:        "already-set",
			contentType: "text/html; charset=windows-1251",
			body:        []byte(`<html><head><meta charset="utf-8"></head></html>`),
			wantCharset: "windows-1251",
		},
		{
			name:        "bom-utf8",
			contentType: "text/html",
			body:        append([]byte{0xEF, 0xBB, 0xBF}, []byte(`<html></html>`)...),
			wantCharset: "utf-8",
		},
		{
			name:        "no-info-defaults-to-empty-param-so-charset-returns-utf8",
			contentType: "text/html",
			body:        []byte(`<html></html>`),
			wantCharset: "UTF-8", // Charset() returns UTF-8 if not in params
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := NewContentType(tt.contentType, nil)
			if err != nil {
				t.Fatalf("NewContentType failed: %v", err)
			}
			c.DetectEncoding(tt.body)
			if tt.name == "no-info-defaults-to-empty-param-so-charset-returns-utf8" {
				if got := c.Charset(); got != tt.wantCharset {
					t.Errorf("Charset() = %v, want %v", got, tt.wantCharset)
				}
			} else {
				if got := c.Params["charset"]; got != tt.wantCharset {
					t.Errorf("Params['charset'] = %v, want %v", got, tt.wantCharset)
				}
			}
		})
	}
}

func TestNewContentTypeRobust(t *testing.T) {
	c, err := NewContentType("text/html; charset=invalid=abc", nil)
	if err != nil {
		t.Fatalf("should not return error even for malformed: %v", err)
	}
	if c.MediaType != "text/html; charset=invalid=abc" {
		t.Errorf("got %v", c.MediaType)
	}
}
