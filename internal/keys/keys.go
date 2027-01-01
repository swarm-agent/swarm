// Package keys keeps what connects Swarm to services: keys that a person pasted, and what a
// sign-in gave. Each has a file of its own that only the user can read, and is nowhere else:
// not in the database, the settings, a log, an error or an answer of the API.
package keys

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Name is the name of the folder, inside that of Swarm.
const Name = "keys"

// Folder has one file for each secret.
type Folder string

func In(dir string) Folder { return Folder(filepath.Join(dir, Name)) }

// Of is the secret with that name. Ask only once for each: it holds the lock for Renew.
func (f Folder) Of(name string) *Key { return &Key{file: filepath.Join(string(f), name)} }

// Key is one secret. Printing it shows only where it is.
type Key struct {
	file string
	mu   sync.Mutex
}

func (k *Key) String() string { return "the key in " + k.file }

// Get is empty if there is none. It reads the file each time, so a new one counts at once.
func (k *Key) Get() (string, error) {
	b, err := os.ReadFile(k.file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}

// Set replaces the secret as one step, or removes it if the new one is empty.
func (k *Key) Set(secret string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.set(secret)
}

func (k *Key) set(secret string) error {
	if secret == "" {
		if err := os.Remove(k.file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	dir := filepath.Dir(k.file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // it can be older
		return err
	}
	f, err := os.CreateTemp(dir, ".new-") // with 0600
	if err != nil {
		return err
	}
	_, err = f.WriteString(secret)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), k.file)
	}
	if d, e := os.Open(dir); err == nil && e == nil { // the new name has to be on the disk too, where that can be asked for
		d.Sync()
		d.Close()
	}
	if err != nil {
		os.Remove(f.Name())
		return fmt.Errorf("the key could not be saved: %w", err)
	}
	return nil
}

// Renew replaces a secret that has run out, such as a token, by what renew makes of it. Many
// agents can call it at once with the one they used: only the first renews, and the others
// get what it got. If renew gives an error the old one stays.
func (k *Key) Renew(ctx context.Context, used string, renew func(ctx context.Context, old string) (string, error)) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	now, err := k.Get()
	if err != nil || now != used {
		return now, err
	}
	// An agent that is stopped now must not lose a token that can be used only once.
	secret, err := renew(context.WithoutCancel(ctx), now)
	if err != nil {
		return "", err
	}
	return secret, k.set(secret)
}
