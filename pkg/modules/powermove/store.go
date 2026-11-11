// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package powermove

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	MaxTasks = 500
	maxBytes = 64 << 10
	maxRuns  = 32
)

var (
	ErrNotFound    = errors.New("powermove run not found or expired")
	ErrConflict    = errors.New("powermove revision conflict; read the run before retrying")
	ErrInvalid     = errors.New("invalid powermove state")
	ErrClosed      = errors.New("powermove storage is closed")
	ErrUnavailable = errors.New("powermove storage unavailable")
	ErrLimit       = errors.New("powermove run limit reached; end an existing run")
)

type Checkpoint struct {
	RuleVersion int     `json:"rule_version"`
	Rules       string  `json:"rules"`
	Approvals   string  `json:"approvals"`
	Outcome     string  `json:"outcome"`
	ResourceIDs []int64 `json:"resource_ids,omitempty"`
}

type Run struct {
	ID         string     `json:"id"`
	OwnerID    int64      `json:"owner_id"`
	Scope      string     `json:"scope"`
	TaskIDs    []int64    `json:"task_ids"`
	Cursor     int        `json:"cursor"`
	Revision   int64      `json:"revision"`
	Checkpoint Checkpoint `json:"checkpoint"`
	Created    time.Time  `json:"created"`
	Expires    time.Time  `json:"expires"`
	Ephemeral  bool       `json:"ephemeral"`
}

// Store contains workflow checkpoints only. It has no database or task-write dependency.
type Store struct {
	mu        sync.Mutex
	path      string
	ephemeral bool
	root      *os.Root
	lock      *os.File
	lease     *os.File
	namespace string
	closed    bool
}

func ParseEphemeral(value string) (bool, error) {
	switch value {
	case "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, fmt.Errorf("VIKUNJA_POWERMOVE_EPHEMERAL accepts exactly 0 or 1: %w", ErrInvalid)
	}
}

func New(path string, ephemeral bool) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, ErrInvalid
	}
	s := &Store{path: path, ephemeral: ephemeral}
	// Ephemeral startup must fail closed even before the first tool call.
	if ephemeral {
		if err := s.initialize(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func randomID() string {
	return rand.Text()
}

func validID(id string) bool {
	if len(id) != 26 {
		return false
	}
	for _, c := range id {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", c) {
			return false
		}
	}
	return true
}

func openLock(root *os.Root, name string, create bool) (*os.File, error) {
	flags := os.O_RDWR | noFollowFlag
	if create {
		flags |= os.O_CREATE
	}
	f, err := root.OpenFile(name, flags, 0o600)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		_ = f.Close()
		return nil, ErrUnavailable
	}
	return f, nil
}

func (s *Store) initialize() error {
	if s.closed {
		return ErrClosed
	}
	if s.root != nil {
		return nil
	}
	if err := os.MkdirAll(s.path, 0o700); err != nil {
		return ErrUnavailable
	}
	info, err := os.Lstat(s.path)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return ErrUnavailable
	}
	root, err := os.OpenRoot(s.path)
	if err != nil {
		return ErrUnavailable
	}
	lock, err := openLock(root, ".lock", true)
	if err != nil {
		_ = root.Close()
		return err
	}
	if err = lockFile(lock, false); err != nil {
		_ = lock.Close()
		_ = root.Close()
		return ErrUnavailable
	}
	defer unlockFile(lock) //nolint:errcheck // Closing releases the lock on failures.
	s.root, s.lock = root, lock
	if err := s.prepareNamespace(); err != nil {
		_ = lock.Close()
		_ = root.Close()
		s.root, s.lock = nil, nil
		return err
	}
	return nil
}

func (s *Store) prepareNamespace() error {
	s.namespace = "persistent"
	if s.ephemeral {
		if err := s.cleanupInactive(); err != nil {
			return err
		}
		s.namespace = "run-" + randomID()
	}
	if err := s.root.Mkdir(s.namespace, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return ErrUnavailable
	}
	info, err := s.root.Lstat(s.namespace)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return ErrUnavailable
	}
	if !s.ephemeral {
		return s.cleanupTemporary()
	}
	s.lease, err = openLock(s.root, s.namespace+"/.active", true)
	if err != nil {
		return err
	}
	if err := lockFile(s.lease, true); err != nil {
		_ = s.lease.Close()
		s.lease = nil
		return ErrUnavailable
	}
	return nil
}

// Only namespaces created by this implementation qualify. A live instance holds its lease.
func (s *Store) cleanupInactive() error {
	entries, err := readDirectory(s.root, ".")
	if err != nil {
		return ErrUnavailable
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !strings.HasPrefix(name, "run-") || !validID(strings.TrimPrefix(name, "run-")) {
			continue
		}
		lease, err := openLock(s.root, name+"/.active", false)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if lockFile(lease, true) != nil {
			_ = lease.Close()
			continue
		}
		err = s.root.RemoveAll(name)
		_ = lease.Close()
		if err != nil {
			return ErrUnavailable
		}
	}
	return nil
}

func (s *Store) locked(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.initialize(); err != nil {
		return err
	}
	if err := lockFile(s.lock, false); err != nil {
		return ErrUnavailable
	}
	defer unlockFile(s.lock) //nolint:errcheck // Descriptor remains owned until Close.
	return fn()
}

func filename(owner int64, id string) (string, error) {
	if owner <= 0 || !validID(id) {
		return "", ErrNotFound
	}
	return strconv.FormatInt(owner, 10) + "-" + id + ".json", nil
}

func (s *Store) read(owner int64, id string) (*Run, error) {
	name, err := filename(owner, id)
	if err != nil {
		return nil, err
	}
	f, err := s.root.OpenFile(s.namespace+"/"+name, os.O_RDONLY|noFollowFlag, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return nil, ErrUnavailable
	}
	var run Run
	if json.Unmarshal(data, &run) != nil || run.OwnerID != owner || run.ID != id || run.Cursor < 0 || run.Cursor > len(run.TaskIDs) || len(run.TaskIDs) > MaxTasks {
		return nil, ErrUnavailable
	}
	if !time.Now().Before(run.Expires) {
		if err := s.root.Remove(s.namespace + "/" + name); err != nil {
			return nil, ErrUnavailable
		}
		return nil, ErrNotFound
	}
	return &run, nil
}

func (s *Store) write(run *Run) error {
	data, err := json.Marshal(run)
	if err != nil || len(data) > maxBytes {
		return ErrInvalid
	}
	name, err := filename(run.OwnerID, run.ID)
	if err != nil {
		return err
	}
	tmp := s.namespace + "/.tmp-" + randomID()
	f, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|noFollowFlag, 0o600)
	if err != nil {
		return ErrUnavailable
	}
	defer s.root.Remove(tmp) //nolint:errcheck // Rename removes the temporary name on success.
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		return ErrUnavailable
	}
	if err := s.root.Rename(tmp, s.namespace+"/"+name); err != nil {
		return ErrUnavailable
	}
	return s.syncDirectory()
}

func (s *Store) syncDirectory() error {
	directory, err := s.root.Open(s.namespace)
	if err != nil {
		return ErrUnavailable
	}
	defer directory.Close()
	if err := directory.Sync(); err != nil {
		return ErrUnavailable
	}
	return nil
}

func validateCheckpoint(c Checkpoint) error {
	if c.RuleVersion < 1 || len(c.Rules) > 8192 || len(c.Approvals) > 8192 || len(c.Outcome) > 8192 || len(c.ResourceIDs) > MaxTasks {
		return ErrInvalid
	}
	for _, id := range c.ResourceIDs {
		if id <= 0 {
			return ErrInvalid
		}
	}
	return nil
}

func (s *Store) Start(owner int64, scope string, ids []int64, checkpoint Checkpoint) (*Run, error) {
	if owner <= 0 || scope == "" || len(scope) > 2048 || len(ids) == 0 || len(ids) > MaxTasks {
		return nil, ErrInvalid
	}
	if err := validateCheckpoint(checkpoint); err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return nil, ErrInvalid
		}
		seen[id] = true
	}
	lifetime := 30 * 24 * time.Hour
	if s.ephemeral {
		lifetime = 24 * time.Hour
	}
	run := &Run{
		ID: randomID(), OwnerID: owner, Scope: scope, TaskIDs: append([]int64(nil), ids...),
		Revision: 1, Checkpoint: checkpoint, Created: time.Now(), Expires: time.Now().Add(lifetime), Ephemeral: s.ephemeral,
	}
	err := s.locked(func() error {
		if err := s.prune(owner); err != nil {
			return err
		}
		return s.write(run)
	})
	return run, err
}

func (s *Store) prune(owner int64) error {
	entries, err := readDirectory(s.root, s.namespace)
	if err != nil {
		return ErrUnavailable
	}
	count := 0
	prefix := strconv.FormatInt(owner, 10) + "-"
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".json")
		_, err := s.read(owner, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		count++
	}
	if count >= maxRuns {
		return ErrLimit
	}
	return nil
}

func (s *Store) Read(owner int64, id string) (run *Run, err error) {
	err = s.locked(func() error {
		run, err = s.read(owner, id)
		return err
	})
	return run, err
}

// Update never executes a task. Advancing changes exactly one cursor position.
func (s *Store) Update(owner int64, id string, revision int64, checkpoint *Checkpoint, advance bool) (run *Run, err error) {
	err = s.locked(func() error {
		run, err = s.read(owner, id)
		if err != nil {
			return err
		}
		if run.Revision != revision {
			return ErrConflict
		}
		if checkpoint != nil {
			if err := validateCheckpoint(*checkpoint); err != nil {
				return err
			}
			if checkpoint.RuleVersion < run.Checkpoint.RuleVersion || (checkpoint.Rules != run.Checkpoint.Rules && checkpoint.RuleVersion == run.Checkpoint.RuleVersion) {
				return ErrInvalid
			}
			run.Checkpoint = *checkpoint
		}
		if advance {
			if run.Cursor >= len(run.TaskIDs) {
				return ErrInvalid
			}
			run.Cursor++
		}
		run.Revision++
		return s.write(run)
	})
	return run, err
}

func (s *Store) End(owner int64, id string, revision int64) error {
	return s.locked(func() error {
		run, err := s.read(owner, id)
		if err != nil {
			return err
		}
		if run.Revision != revision {
			return ErrConflict
		}
		name, err := filename(owner, id)
		if err != nil {
			return err
		}
		if err := s.root.Remove(s.namespace + "/" + name); err != nil {
			return ErrUnavailable
		}
		return s.syncDirectory()
	})
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.root == nil {
		return nil
	}
	var cleanupErr error
	if s.ephemeral {
		if err := lockFile(s.lock, false); err != nil {
			return errors.Join(ErrUnavailable, s.lease.Close(), s.lock.Close(), s.root.Close())
		}
		cleanupErr = s.root.RemoveAll(s.namespace)
		_ = s.lease.Close()
	}
	return errors.Join(cleanupErr, s.lock.Close(), s.root.Close())
}

func readDirectory(root *os.Root, path string) ([]os.DirEntry, error) {
	directory, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	return directory.ReadDir(-1)
}

func (s *Store) cleanupTemporary() error {
	entries, err := readDirectory(s.root, s.namespace)
	if err != nil {
		return ErrUnavailable
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, ".tmp-") || !validID(strings.TrimPrefix(name, ".tmp-")) {
			continue
		}
		if err := s.root.Remove(s.namespace + "/" + name); err != nil {
			return ErrUnavailable
		}
	}
	return nil
}
