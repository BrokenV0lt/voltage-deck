package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var autoBackupMu sync.Mutex

// Backups of the whole setup (profiles, keys, settings). They never contain the OBS password.

const (
	autoBackupPrefix = "voltage-deck-auto-"
	autoBackupKeep   = 14      // newest automatic backups kept
	maxBackupSize    = 8 << 20 // refuse bigger files on restore
)

// BackupBytes is the setup as a backup file, without the OBS password.
func BackupBytes(c *Config) ([]byte, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var cp Config
	if err := json.Unmarshal(raw, &cp); err != nil {
		return nil, err
	}
	cp.Settings.OBSPassword, cp.Settings.OBSPasswordProtected = "", ""
	cp.Settings.TwitchAuth = ""
	return json.MarshalIndent(&cp, "", " ")
}

// LoadBackup reads and checks a backup file.
func LoadBackup(path string) (*Config, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxBackupSize {
		return nil, errors.New("file is too big to be a Voltage Deck backup")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// check before Normalize, which would fill in default profiles and make any JSON look like a backup
	var probe struct {
		Profiles []json.RawMessage `json:"profiles"`
	}
	if json.Unmarshal(raw, &probe) != nil || len(probe.Profiles) == 0 {
		return nil, errors.New("that file isn't a Voltage Deck backup")
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, errors.New("that file isn't a Voltage Deck backup")
	}
	c.Normalize()
	return &c, nil
}

// WriteAutoBackup keeps one automatic backup per day in dir (rewritten when the setup changes that day)
// and removes automatic backups beyond the newest autoBackupKeep. Returns the file written, or "" if unchanged.
func WriteAutoBackup(dir string, data []byte, now time.Time) (string, error) {
	autoBackupMu.Lock()
	defer autoBackupMu.Unlock()
	if dir == "" {
		return "", errors.New("no backup folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f := filepath.Join(dir, autoBackupPrefix+now.Format("2006-01-02")+".json")
	if old, err := os.ReadFile(f); err == nil && bytes.Equal(old, data) {
		return "", nil
	}
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, f); err != nil {
		return "", err
	}
	list := ListAutoBackups(dir)
	for i := autoBackupKeep; i < len(list); i++ {
		os.Remove(list[i].Path)
	}
	return f, nil
}

// BackupFile is one automatic backup.
type BackupFile struct {
	Path string
	Day  time.Time
}

func (b BackupFile) Label() string {
	return b.Day.Format("Mon Jan 2, 2006")
}

// ListAutoBackups lists automatic backups in dir, newest first. Only our own file names count.
func ListAutoBackups(dir string) []BackupFile {
	ents, _ := os.ReadDir(dir)
	var out []BackupFile
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, autoBackupPrefix) || !strings.HasSuffix(n, ".json") {
			continue
		}
		d, err := time.Parse("2006-01-02", strings.TrimSuffix(strings.TrimPrefix(n, autoBackupPrefix), ".json"))
		if err != nil {
			continue
		}
		out = append(out, BackupFile{Path: filepath.Join(dir, n), Day: d})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day.After(out[j].Day) })
	return out
}

// RestoreKeepingSecrets returns the backup with this PC's OBS password and board choices carried over
// when the backup doesn't have its own.
func RestoreKeepingSecrets(backup *Config, current *Config) *Config {
	s := &backup.Settings
	if s.OBSPassword == "" && s.OBSPasswordProtected == "" {
		s.OBSPassword = current.Settings.OBSPassword
	}
	s.TwitchAuth = current.Settings.TwitchAuth // a sign-in is never taken from a backup
	if s.TwitchClientID == "" {
		s.TwitchClientID = current.Settings.TwitchClientID
	}
	if s.BoardPicks == nil {
		s.BoardPicks = map[string]string{}
	}
	for k, v := range current.Settings.BoardPicks {
		if _, ok := s.BoardPicks[k]; !ok {
			s.BoardPicks[k] = v
		}
	}
	if s.LastBoard == nil {
		s.LastBoard = current.Settings.LastBoard
	}
	return backup
}

func backupSummary(c *Config) string {
	keys := 0
	for _, p := range c.Profiles {
		for _, pg := range p.Pages {
			for _, k := range pg.Keys {
				if k != nil && k.Action != nil && k.Action.Type != "none" && k.Action.Type != "" {
					keys++
				}
			}
		}
	}
	return fmt.Sprintf("%d profile(s), %d key(s) set", len(c.Profiles), keys)
}
