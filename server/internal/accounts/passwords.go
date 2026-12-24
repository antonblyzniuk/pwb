package accounts

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"pwb/internal/core"
)

// Passwords and API secrets are kept in Django's format, pbkdf2_sha256$<rounds>$<salt>$<hash>: the
// first version of the program must still understand them.

const rounds = 1200000 // what Django 6.0 uses

// A hash takes a fifth of a second of one CPU, on purpose. Two at a time: a burst of sign-ins waits
// in line instead of taking the CPU from everybody else.
var slots = make(chan struct{}, 2)

func derive(ctx context.Context, plain, salt string, n, size int) ([]byte, error) {
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-slots }()
	return pbkdf2.Key(sha256.New, plain, []byte(salt), n, size)
}

const saltLetters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// Hash makes a new salted hash.
func Hash(ctx context.Context, plain string) (string, error) {
	salt := make([]byte, 0, 22)
	for b := make([]byte, 1); len(salt) < cap(salt); {
		_, _ = rand.Read(b)
		if int(b[0]) < 256/len(saltLetters)*len(saltLetters) {
			salt = append(salt, saltLetters[int(b[0])%len(saltLetters)])
		}
	}
	key, err := derive(ctx, plain, string(salt), rounds, sha256.Size)
	if err != nil {
		return "", err
	}
	return "pbkdf2_sha256$" + strconv.Itoa(rounds) + "$" + string(salt) + "$" + base64.StdEncoding.EncodeToString(key), nil
}

// Check compares a password with a hash. Old: it is right, but the hash should be made anew.
func Check(ctx context.Context, plain, encoded string) (right, old bool, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false, false, nil // "!…" marks an account without a password
	}
	n, err1 := strconv.Atoi(parts[1])
	want, err2 := base64.StdEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil || n < 1 || len(want) != sha256.Size {
		return false, false, nil
	}
	got, err := derive(ctx, plain, parts[2], n, len(want))
	if err != nil {
		return false, false, err
	}
	right = subtle.ConstantTimeCompare(got, want) == 1
	return right, right && (n != rounds || len(parts[2]) < 22), nil
}

//go:embed common-passwords.txt.gz
var commonPasswords string // Django's list

func common(plain string) bool {
	plain = core.Strip(strings.ToLower(plain))
	z, err := gzip.NewReader(strings.NewReader(commonPasswords))
	if err != nil {
		return false
	}
	for lines := bufio.NewScanner(z); lines.Scan(); {
		if core.Strip(lines.Text()) == plain {
			return true
		}
	}
	return false
}

// Problems says why a password is too weak. The user is nil for a new account.
func Problems(plain string, user *core.User) (out core.Messages) {
	if user != nil {
		for _, about := range []struct{ name, value string }{{"first name", user.FirstName}, {"last name", user.LastName}, {"email", user.Email}} {
			if similar(strings.ToLower(plain), strings.ToLower(about.value)) {
				out = append(out, "The password is too similar to the "+about.name+".")
				break
			}
		}
	}
	if utf8.RuneCountInString(plain) < 8 {
		out = append(out, "This password is too short. It must contain at least 8 characters.")
	}
	if common(plain) {
		out = append(out, "This password is too common.")
	}
	if plain != "" && strings.IndexFunc(plain, func(r rune) bool { return !core.IsDigit(r) }) < 0 {
		out = append(out, "This password is entirely numeric.")
	}
	return out
}

// similar: the password has 70 % of its letters in common with the value or with one word of it.
func similar(plain, value string) bool {
	words := strings.FieldsFunc(value, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' })
	for _, word := range append(words, value) {
		a, b := []rune(plain), []rune(word)
		if len(b) == 0 || len(a) >= 10*len(b) && float64(len(b)) < 0.35*float64(len(a)) {
			continue
		}
		have := map[rune]int{}
		for _, r := range b {
			have[r]++
		}
		same := 0
		for _, r := range a {
			if have[r] > 0 {
				have[r]--
				same++
			}
		}
		if 2*float64(same)/float64(len(a)+len(b)) >= 0.7 {
			return true
		}
	}
	return false
}
