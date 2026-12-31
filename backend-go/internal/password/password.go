// Package password hashes passwords with bcrypt, as the Java backend does.
package password

import (
	"context"
	"errors"
	"runtime"

	"golang.org/x/crypto/bcrypt"
)

const (
	cost = 12

	// longest is what bcrypt looks at. Go refuses longer passwords, and Java has always ignored the rest.
	longest = 72

	// The hash of a random password nobody knows. It is checked when there is no hash, so that an answer takes as long as
	// for a wrong password.
	nobodys = "$2a$12$J75O0QirD0cea8z9rWcvA.gMOIkeWdTtt23xohl0w21umLLSKQSKS"
)

// running limits how many are computed at once to the number of CPUs; each takes about 0.2 s of CPU.
var running = make(chan struct{}, runtime.GOMAXPROCS(0))

func limited[T any](ctx context.Context, work func() (T, error)) (result T, err error) {
	select {
	case running <- struct{}{}:
		defer func() { <-running }()
		return work()
	case <-ctx.Done():
		return result, ctx.Err()
	}
}

func Hash(ctx context.Context, text string) (string, error) {
	return limited(ctx, func() (string, error) {
		hash, err := bcrypt.GenerateFromPassword(relevant(text), cost)
		return string(hash), err
	})
}

// Matches compares a password with a hash. Without a hash it is false, and takes the same time.
func Matches(ctx context.Context, text, hash string) (bool, error) {
	return limited(ctx, func() (bool, error) {
		known := hash != ""
		if !known {
			hash = nobodys
		}
		err := bcrypt.CompareHashAndPassword([]byte(hash), relevant(text))
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return false, nil
		}
		return known && err == nil, err
	})
}

func relevant(text string) []byte {
	b := []byte(text)
	return b[:min(len(b), longest)]
}
