package configsync

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	// Prefix identifies a gzip+base64url encoded GBF Auto Runner config sync bundle.
	Prefix         = "GBF1:"
	CurrentVersion = 1
	maxDecodedSize = 4 * 1024 * 1024 // 4 MB safety limit
)

// Bundle holds all user-configurable settings exported/imported between PC and Android.
type Bundle struct {
	Version    int             `json:"v"`
	ExportedAt string          `json:"exportedAt,omitempty"`
	Bookmarks  json.RawMessage `json:"bookmarks,omitempty"`
	Plan       json.RawMessage `json:"plan,omitempty"`
	Assist     json.RawMessage `json:"assist,omitempty"`
	UISettings json.RawMessage `json:"uiSettings,omitempty"`
}

// ImportResult reports which sections were successfully applied during import.
type ImportResult struct {
	Bookmarks  bool `json:"bookmarks"`
	Plan       bool `json:"plan"`
	Assist     bool `json:"assist"`
	UISettings bool `json:"uiSettings"`
}

// Encode serializes b as a compact single-line "GBF1:<base64url(gzip(json))>" string.
func Encode(b Bundle) (string, error) {
	if b.Version <= 0 {
		b.Version = CurrentVersion
	}
	if b.ExportedAt == "" {
		b.ExportedAt = time.Now().Format(time.RFC3339)
	}
	rawJSON, err := json.Marshal(b)
	if err != nil {
		return "", fmt.Errorf("marshal config bundle: %w", err)
	}

	var gzBuf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
	if err != nil {
		return "", fmt.Errorf("create gzip writer: %w", err)
	}
	if _, err := zw.Write(rawJSON); err != nil {
		_ = zw.Close()
		return "", fmt.Errorf("compress config bundle: %w", err)
	}
	if err := zw.Close(); err != nil {
		return "", fmt.Errorf("finalize gzip config bundle: %w", err)
	}

	encoded := base64.RawURLEncoding.EncodeToString(gzBuf.Bytes())
	return Prefix + encoded, nil
}

// Decode parses either a "GBF1:<base64url(gzip(json))>" string or raw JSON into a Bundle.
func Decode(input string) (Bundle, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return Bundle{}, errors.New("配置字符串为空")
	}

	var rawJSON []byte
	if strings.HasPrefix(trimmed, Prefix) {
		payload := strings.TrimPrefix(trimmed, Prefix)
		// Strip accidental whitespace/newlines introduced when copying across chat apps.
		payload = strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, payload)
		if payload == "" {
			return Bundle{}, errors.New("配置字符串内容为空")
		}
		compressed, err := base64.RawURLEncoding.DecodeString(payload)
		if err != nil {
			// Fallback to standard padded URL encoding if manually modified.
			compressed, err = base64.URLEncoding.DecodeString(payload)
			if err != nil {
				return Bundle{}, fmt.Errorf("配置字符串 Base64 解码失败: %w", err)
			}
		}
		zr, err := gzip.NewReader(bytes.NewReader(compressed))
		if err != nil {
			return Bundle{}, fmt.Errorf("配置字符串解压失败: %w", err)
		}
		defer zr.Close()
		rawJSON, err = io.ReadAll(io.LimitReader(zr, maxDecodedSize+1))
		if err != nil {
			return Bundle{}, fmt.Errorf("读取解压配置失败: %w", err)
		}
		if len(rawJSON) > maxDecodedSize {
			return Bundle{}, errors.New("配置数据体积超出安全限制")
		}
	} else if strings.HasPrefix(trimmed, "{") {
		rawJSON = []byte(trimmed)
	} else {
		return Bundle{}, errors.New("无效的配置字符串格式（应以 GBF1: 开头或为合法 JSON）")
	}

	var b Bundle
	if err := json.Unmarshal(rawJSON, &b); err != nil {
		return Bundle{}, fmt.Errorf("配置 JSON 解析失败: %w", err)
	}
	if len(bytes.TrimSpace(b.Bookmarks)) == 0 &&
		len(bytes.TrimSpace(b.Plan)) == 0 &&
		len(bytes.TrimSpace(b.Assist)) == 0 &&
		len(bytes.TrimSpace(b.UISettings)) == 0 {
		return Bundle{}, errors.New("配置串中未包含任何可导入项")
	}
	return b, nil
}
