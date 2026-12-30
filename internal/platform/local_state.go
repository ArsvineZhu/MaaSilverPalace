package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// LocalState is the fixed-account persistent runtime state stored at
// <UserDataDir>/state/local_state.json.
type LocalState struct {
	VerifiedSettings VerifiedSettingsState `json:"verified_settings"`
	ConfirmedTeam    ConfirmedTeamState    `json:"confirmed_team"`
	UnlockedHints    UnlockedHintsState    `json:"unlocked_hints"`
}

type VerifiedSettingsState struct {
	NorthLocked      *bool `json:"north_locked,omitempty"`
	SimplifiedCombat *bool `json:"simplified_combat,omitempty"`
	RadarEnabled     *bool `json:"radar_enabled,omitempty"`
	KeycapsShown     *bool `json:"keycaps_shown,omitempty"`
	CameraShakeZero  *bool `json:"camera_shake_zero,omitempty"`
}

type ConfirmedTeamState struct {
	Slots       [4]string `json:"slots"`
	MainDpsSlot int       `json:"main_dps_slot"`
	UpdatedAt   string    `json:"updated_at,omitempty"`
}

type UnlockedHintsState struct {
	TrialTier   map[string]int `json:"trial_tier,omitempty"`
	CoffeeHall  int            `json:"coffee_hall,omitempty"`
	ScarletDiff int            `json:"scarlet_diff,omitempty"`
}

// LocalStateStore manages concurrent and cross-process safe reads/writes to local_state.json.
type LocalStateStore struct {
	mu       sync.Mutex
	path     string
	lockPath string
}

func NewLocalStateStore(userDataDir string) *LocalStateStore {
	dir := filepath.Join(userDataDir, "state")
	return &LocalStateStore{
		path:     filepath.Join(dir, "local_state.json"),
		lockPath: filepath.Join(dir, "local_state.lock"),
	}
}

func (s *LocalStateStore) Load() (LocalState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(filepath.Dir(s.path)); err == nil {
		release, lockErr := acquireLockFile(s.lockPath, 3*time.Second)
		if lockErr != nil {
			return LocalState{}, lockErr
		}
		defer release()
	}
	return s.loadUnlocked()
}

func (s *LocalStateStore) loadUnlocked() (LocalState, error) {
	var st LocalState
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return normalizeLocalState(st), nil
		}
		return st, fmt.Errorf("read local state %s: %w", s.path, err)
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return st, fmt.Errorf("parse local state %s: %w", s.path, err)
	}
	return normalizeLocalState(st), nil
}

func normalizeLocalState(st LocalState) LocalState {
	if st.UnlockedHints.TrialTier == nil {
		st.UnlockedHints.TrialTier = map[string]int{}
	}
	return st
}

// Update performs a lockfile-guarded read-modify-write using atomic temp-file Sync + Close + Rename.
func (s *LocalStateStore) Update(fn func(st *LocalState) error) (LocalState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return LocalState{}, fmt.Errorf("mkdir local state dir: %w", err)
	}
	release, err := acquireLockFile(s.lockPath, 3*time.Second)
	if err != nil {
		return LocalState{}, err
	}
	defer release()

	st, err := s.loadUnlocked()
	if err != nil {
		return LocalState{}, err
	}
	if fn != nil {
		if err := fn(&st); err != nil {
			return st, err
		}
	}
	st = normalizeLocalState(st)
	if err := writeAtomicJSON(s.path, st); err != nil {
		return st, err
	}
	return st, nil
}

// ClearVerifiedSettings immediately clears all cached verified settings (e.g. when restored on exit).
func (s *LocalStateStore) ClearVerifiedSettings() error {
	_, err := s.Update(func(st *LocalState) error {
		st.VerifiedSettings = VerifiedSettingsState{}
		return nil
	})
	return err
}

// SetConfirmedTeam atomically stores a full 4-slot team. Partial (<4 non-empty slots) arrays
// are rejected so transient HUD reads can never overwrite a valid confirmed team.
func (s *LocalStateStore) SetConfirmedTeam(slots [4]string, mainDpsSlot int) error {
	for i, name := range slots {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("reject partial confirmed team: slot %d is empty", i)
		}
	}
	if mainDpsSlot < 0 || mainDpsSlot >= 4 {
		return fmt.Errorf("invalid main_dps_slot %d (must be 0..3)", mainDpsSlot)
	}
	_, err := s.Update(func(st *LocalState) error {
		var trimmed [4]string
		for i, name := range slots {
			trimmed[i] = strings.TrimSpace(name)
		}
		st.ConfirmedTeam = ConfirmedTeamState{
			Slots:       trimmed,
			MainDpsSlot: mainDpsSlot,
			UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
		}
		return nil
	})
	return err
}

type lockFilePayload struct {
	PID  int   `json:"pid"`
	TsMs int64 `json:"ts_ms"`
}

const staleLockAge = 30 * time.Second

func isLockFileStale(lockPath string) bool {
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		// Unreadable or already removed; let next O_CREATE|O_EXCL attempt retry.
		return false
	}
	var payload lockFilePayload
	if json.Unmarshal(raw, &payload) == nil && payload.PID > 0 {
		if !isProcessAlive(payload.PID) {
			return true
		}
		if payload.TsMs > 0 && time.Since(time.UnixMilli(payload.TsMs)) > staleLockAge {
			return true
		}
		return false
	}
	// Fallback to file mtime if legacy/truncated lockfile cannot be parsed as JSON.
	if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > staleLockAge {
		return true
	}
	return false
}

func acquireLockFile(lockPath string, timeout time.Duration) (func(), error) {
	deadline := time.Now().Add(timeout)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			payload, mErr := json.Marshal(lockFilePayload{
				PID:  os.Getpid(),
				TsMs: time.Now().UnixMilli(),
			})
			if mErr == nil {
				_, _ = f.Write(payload)
			}
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("open lockfile %s: %w", lockPath, err)
		}
		if isLockFileStale(lockPath) {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timeout acquiring lockfile %s", lockPath)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func writeAtomicJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".local_state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file to %s: %w", path, err)
	}
	cleanup = false
	return nil
}
