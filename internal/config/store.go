package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sync"
)

// Store holds the current config, saves changes to the file and tells
// subscribers about them. It is safe for concurrent use.
//
// Changes made to the file by hand while the service runs are not picked
// up; they are read on the next start.
type Store struct {
	path string

	mu  sync.Mutex
	cfg Config
	// raw is the file as last read or written, so keys picontrol doesn't
	// know survive a save.
	raw  map[string]any
	subs map[chan Config]struct{}
}

// Load reads the config file at path. Keys the file leaves out get their
// default values; for button.actions, gestures the file leaves out keep
// their default action. If the file doesn't exist, the defaults are used
// and written to it. An invalid file is an error, which is a
// ValidationErrors when the values are the problem.
func Load(path string) (*Store, error) {
	s := &Store{path: path, cfg: Default(), raw: map[string]any{}, subs: map[chan Config]struct{}{}}

	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := s.save(s.cfg); err != nil {
			return nil, err
		}
		return s, nil
	case err != nil:
		return nil, err
	}

	// UseNumber keeps unknown numeric values exactly as they were written.
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&s.raw); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(data, &s.cfg); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if err := s.cfg.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// Path returns the config file's path.
func (s *Store) Path() string { return s.path }

// Get returns a copy of the current config.
func (s *Store) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Clone()
}

// Update applies fn to a copy of the current config, validates the result,
// saves it and tells subscribers. If fn, validation or the save fails,
// nothing changes and the error is returned; validation failures are a
// ValidationErrors.
func (s *Store) Update(fn func(*Config) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := s.cfg.Clone()
	if err := fn(&next); err != nil {
		return s.cfg.Clone(), err
	}
	return s.commit(next)
}

// Patch applies a JSON merge patch (RFC 7396) to the current config, such
// as {"leds": {"color": "#ff0000"}}: objects merge, other values replace
// the old ones, and null puts a key back to its default. Keys picontrol
// doesn't know, values of the wrong type and invalid values are a
// ValidationErrors; then nothing changes.
func (s *Store) Patch(patch []byte) (Config, error) {
	var p map[string]any
	dec := json.NewDecoder(bytes.NewReader(patch))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil || p == nil {
		return s.Get(), errors.New("the patch must be a JSON object")
	}
	if dec.More() {
		return s.Get(), errors.New("the patch must be a single JSON object")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := toMap(s.cfg)
	if err != nil {
		return s.cfg.Clone(), err
	}
	if errs := unknownKeys(current, p, ""); len(errs) > 0 {
		return s.cfg.Clone(), errs
	}
	merged, err := json.Marshal(applyPatch(current, p))
	if err != nil {
		return s.cfg.Clone(), err
	}
	// Over the defaults, so deleted keys get their default values, as
	// keys missing from the file do in Load.
	next := Default()
	if err := json.Unmarshal(merged, &next); err != nil {
		return s.cfg.Clone(), typeError(err)
	}
	return s.commit(next)
}

// commit validates next, saves it and tells subscribers. Must be called
// with s.mu held.
func (s *Store) commit(next Config) (Config, error) {
	if err := next.Validate(); err != nil {
		return s.cfg.Clone(), err
	}
	if err := s.save(next); err != nil {
		return s.cfg.Clone(), err
	}
	s.cfg = next
	for ch := range s.subs {
		sendLatest(ch, next.Clone())
	}
	return next.Clone(), nil
}

// Subscribe returns a channel that receives the config after each change,
// and a function that ends the subscription. A subscriber that falls behind
// skips straight to the latest config, so it never holds up Update.
func (s *Store) Subscribe() (<-chan Config, func()) {
	ch := make(chan Config, 1)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.subs, ch)
			s.mu.Unlock()
		})
	}
}

// Watch sends the part of the config chosen by pick: first the current
// value, then again whenever it changes. The channel is closed when ctx is
// done. Like Subscribe, a slow reader only sees the latest value.
func Watch[T any](ctx context.Context, s *Store, pick func(Config) T) <-chan T {
	updates, unsubscribe := s.Subscribe()
	out := make(chan T, 1)
	last := pick(s.Get())
	out <- last

	go func() {
		defer close(out)
		defer unsubscribe()
		for {
			select {
			case <-ctx.Done():
				return
			case c := <-updates:
				v := pick(c)
				if reflect.DeepEqual(v, last) {
					continue
				}
				last = v
				sendLatest(out, v)
			}
		}
	}()
	return out
}

// sendLatest puts v into ch, a channel with a buffer of 1, replacing any
// value the reader hasn't taken yet. Only one goroutine may send on ch.
func sendLatest[T any](ch chan T, v T) {
	select {
	case <-ch:
	default:
	}
	ch <- v
}

// save writes c, merged into the keys last read from the file, atomically:
// a temporary file in the same directory is renamed over the real one.
// Must be called with s.mu held, or before s is shared.
func (s *Store) save(c Config) error {
	known, err := toMap(c)
	if err != nil {
		return err
	}
	merged := mergeKnown(s.raw, known)

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(merged); err != nil {
		return err
	}

	if err := writeAtomic(s.path, buf.Bytes()); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	s.raw = merged
	return nil
}

func writeAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()

	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Chmod(0o644); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}

	// Make the rename itself durable. The file is already in place, so a
	// failure here isn't reported.
	if d, derr := os.Open(dir); derr == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}
