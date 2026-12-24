package accounts

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// JSON Web Tokens: HS256 with SECRET_KEY and the claims of the first version, so that everybody
// stays signed in: token_type ("access" or "refresh"), exp, iat, jti, user_id (a text).

const (
	accessLife  = 15 * time.Minute
	refreshLife = 3 * 24 * time.Hour
)

type claims struct {
	Kind string `json:"token_type"`
	Exp  int64  `json:"exp"`
	Iat  int64  `json:"iat"`
	JTI  string `json:"jti"`
	User string `json:"user_id"`
}

var (
	b64       = base64.RawURLEncoding
	jwtHeader = b64.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
)

func mac(secret, text string) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(text))
	return m.Sum(nil)
}

func randomHex(bytes int) string {
	b := make([]byte, bytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newToken(secret, kind string, user int64) string {
	now := time.Now()
	life := accessLife
	if kind == "refresh" {
		life = refreshLife
	}
	body, _ := json.Marshal(claims{Kind: kind, Exp: now.Add(life).Unix(), Iat: now.Unix(), JTI: randomHex(16), User: strconv.FormatInt(user, 10)})
	text := jwtHeader + "." + b64.EncodeToString(body)
	return text + "." + b64.EncodeToString(mac(secret, text))
}

type pair struct {
	Refresh string `json:"refresh"`
	Access  string `json:"access"`
}

func newPair(secret string, user int64) pair {
	return pair{Refresh: newToken(secret, "refresh", user), Access: newToken(secret, "access", user)}
}

// readToken checks a token of one kind. It returns the user's id, or what is wrong. A token
// without a user has the id 0 and named = false.
func readToken(secret, raw, kind string) (user int64, named bool, wrong string) {
	const invalid = "Token is invalid"
	i := strings.LastIndexByte(raw, '.')
	if i < 0 {
		return 0, false, invalid
	}
	head, body, two := strings.Cut(raw[:i], ".")
	decode := func(s string) []byte {
		out, err := b64.DecodeString(strings.TrimRight(s, "="))
		if err != nil {
			return nil
		}
		return out
	}
	var header struct{ Alg string }
	if !two || json.Unmarshal(decode(head), &header) != nil || header.Alg != "HS256" || !hmac.Equal(decode(raw[i+1:]), mac(secret, raw[:i])) {
		return 0, false, invalid
	}
	var c map[string]any
	if json.Unmarshal(decode(body), &c) != nil || c == nil {
		return 0, false, invalid
	}
	now := float64(time.Now().UnixMicro()) / 1e6
	for _, name := range []string{"iat", "nbf"} {
		if v, there := c[name]; there {
			if n, ok := v.(float64); !ok || n > now {
				return 0, false, invalid
			}
		}
	}
	exp, hasExp := c["exp"]
	if hasExp {
		n, ok := exp.(float64)
		if !ok {
			return 0, false, invalid
		}
		if n <= now {
			return 0, false, "Token is expired"
		}
	}
	jti, hasID := c["jti"]
	if _, ok := jti.(string); hasID && !ok {
		return 0, false, invalid
	}
	switch c["token_type"] {
	case kind:
	default:
		if hasExp && hasID {
			if _, there := c["token_type"]; !there {
				return 0, false, "Token has no type"
			}
			return 0, false, "Token has wrong type"
		}
	}
	if !hasExp {
		return 0, false, "Token has no 'exp' claim"
	}
	if !hasID {
		return 0, false, "Token has no id"
	}
	switch id := c["user_id"].(type) {
	case float64:
		return int64(id), true, ""
	case string:
		n, _ := strconv.ParseInt(id, 10, 64)
		return n, true, ""
	}
	return 0, false, ""
}

// equal compares two secrets without telling, by its time, how much of them is the same.
func equal(a, b string) bool { return hmac.Equal(mac("", a), mac("", b)) }
