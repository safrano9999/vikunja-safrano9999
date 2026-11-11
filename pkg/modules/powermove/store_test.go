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
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testStore(t *testing.T, path string, ephemeral bool) *Store {
	t.Helper()
	require.NoError(t, os.Chmod(path, 0o700))
	store, err := New(path, ephemeral)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store
}

func startRun(t *testing.T, store *Store) *Run {
	t.Helper()
	run, err := store.Start(1, "approved scope", []int64{7, 2}, Checkpoint{RuleVersion: 1, Rules: "one at a time"})
	require.NoError(t, err)
	return run
}

func TestPowermoveModes(t *testing.T) {
	for _, value := range []string{"", "true", "false", "2", "01", " 1"} {
		_, err := ParseEphemeral(value)
		require.Error(t, err)
	}
	for _, value := range []string{"0", "1"} {
		mode, err := ParseEphemeral(value)
		require.NoError(t, err)
		assert.Equal(t, value == "1", mode)
	}
}

func TestPowermovePersistenceAndRestart(t *testing.T) {
	for _, ephemeral := range []bool{false, true} {
		t.Run(map[bool]string{true: "temporary", false: "persistent"}[ephemeral], func(t *testing.T) {
			path := t.TempDir()
			store := testStore(t, path, ephemeral)
			run := startRun(t, store)
			info, err := os.Stat(filepath.Join(path, store.namespace))
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
			other := testStore(t, path, ephemeral)
			if ephemeral {
				_, err = other.Read(1, run.ID)
				require.ErrorIs(t, err, ErrNotFound)
				// Another instance's startup cannot remove an active namespace.
				_, err = store.Read(1, run.ID)
				require.NoError(t, err)
			}
			require.NoError(t, store.Close())
			resumed, err := other.Read(1, run.ID)
			if ephemeral {
				require.ErrorIs(t, err, ErrNotFound)
			} else {
				require.NoError(t, err)
				assert.Equal(t, []int64{7, 2}, resumed.TaskIDs)
			}
		})
	}
}

func TestPowermoveIsolationAndRevision(t *testing.T) {
	store := testStore(t, t.TempDir(), true)
	run := startRun(t, store)
	_, err := store.Read(2, run.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = store.Read(1, "../../etc/passwd")
	require.ErrorIs(t, err, ErrNotFound)
	var wg sync.WaitGroup
	outcomes := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, updateErr := store.Update(1, run.ID, 1, nil, true)
			outcomes <- updateErr
		})
	}
	wg.Wait()
	close(outcomes)
	successes := 0
	for err := range outcomes {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrConflict)
		}
	}
	assert.Equal(t, 1, successes)
	current, err := store.Read(1, run.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, current.Cursor)
	assert.Equal(t, int64(2), current.Revision)
	changed := Checkpoint{RuleVersion: 1, Rules: "changed"}
	_, err = store.Update(1, run.ID, 2, &changed, false)
	require.ErrorIs(t, err, ErrInvalid)
	require.ErrorIs(t, store.End(1, run.ID, 1), ErrConflict)
	require.NoError(t, store.End(1, run.ID, 2))
	_, err = store.Read(1, run.ID)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestPowermoveCrashAndExpiry(t *testing.T) {
	path := t.TempDir()
	store := testStore(t, path, true)
	run := startRun(t, store)
	namespace := store.namespace
	// Emulate a process exit: descriptors close, but cleanup has not run.
	require.NoError(t, store.lease.Close())
	require.NoError(t, store.lock.Close())
	require.NoError(t, store.root.Close())
	store.closed = true
	restarted := testStore(t, path, true)
	_, err := os.Stat(filepath.Join(path, namespace))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = restarted.Read(1, run.ID)
	require.ErrorIs(t, err, ErrNotFound)
	expired := startRun(t, restarted)
	expired.Expires = time.Now().Add(-time.Second)
	require.NoError(t, restarted.locked(func() error { return restarted.write(expired) }))
	_, err = restarted.Read(1, expired.ID)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestPowermoveStorageFailureAndSymlinks(t *testing.T) {
	path := t.TempDir()
	require.NoError(t, os.Chmod(path, 0o700))
	outside := filepath.Join(t.TempDir(), "outside")
	require.NoError(t, os.WriteFile(outside, []byte("untouched"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(path, ".lock")))
	_, err := New(path, true)
	require.ErrorIs(t, err, ErrUnavailable)
	store := testStore(t, t.TempDir(), true)
	run := startRun(t, store)
	name, err := filename(1, run.ID)
	require.NoError(t, err)
	file := filepath.Join(store.path, store.namespace, name)
	require.NoError(t, os.Remove(file))
	require.NoError(t, os.Symlink(outside, file))
	_, err = store.Read(1, run.ID)
	require.ErrorIs(t, err, ErrUnavailable)
	content, err := os.ReadFile(outside)
	require.NoError(t, err)
	assert.Equal(t, "untouched", string(content))
	require.NoError(t, store.Close())
	_, err = store.Start(1, "scope", []int64{1}, Checkpoint{RuleVersion: 1})
	require.ErrorIs(t, err, ErrClosed)
}

func TestPowermoveLimits(t *testing.T) {
	store := testStore(t, t.TempDir(), false)
	_, err := store.Start(1, "scope", []int64{1, 1}, Checkpoint{RuleVersion: 1})
	require.ErrorIs(t, err, ErrInvalid)
	for range maxRuns {
		startRun(t, store)
	}
	_, err = store.Start(1, "scope", []int64{1}, Checkpoint{RuleVersion: 1})
	require.ErrorIs(t, err, ErrLimit)
}

func TestPowermoveConcurrentInstances(t *testing.T) {
	path := t.TempDir()
	first := testStore(t, path, false)
	second := testStore(t, path, false)
	run := startRun(t, first)
	outcomes := make(chan error, 2)
	var wg sync.WaitGroup
	for _, store := range []*Store{first, second} {
		wg.Go(func() {
			_, err := store.Update(1, run.ID, 1, nil, true)
			outcomes <- err
		})
	}
	wg.Wait()
	close(outcomes)
	successes := 0
	for err := range outcomes {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrConflict)
		}
	}
	assert.Equal(t, 1, successes)
}

func TestPowermoveCleanupBoundaries(t *testing.T) {
	path := t.TempDir()
	require.NoError(t, os.Chmod(path, 0o700))
	unrelated := filepath.Join(path, "run-"+randomID())
	require.NoError(t, os.Mkdir(unrelated, 0o700))
	testStore(t, path, true)
	_, err := os.Stat(unrelated)
	require.NoError(t, err, "unmarked directories are never removed")
	persistent := testStore(t, path, false)
	startRun(t, persistent)
	leftover := filepath.Join(path, "persistent", ".tmp-"+randomID())
	require.NoError(t, os.WriteFile(leftover, []byte("incomplete checkpoint"), 0o600))
	require.NoError(t, persistent.Close())
	restarted := testStore(t, path, false)
	startRun(t, restarted)
	_, err = os.Stat(leftover)
	require.True(t, os.IsNotExist(err))
}
