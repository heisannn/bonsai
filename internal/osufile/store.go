package osufile

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/heisannn/bonsai/internal/db/sqlc"
)

type Store struct {
	DataDir string
	BaseURL string
	Client  *http.Client
	Logger  *slog.Logger
}

const maxOsuFileSize = 16 << 20

func (s Store) osuFileDir() string { return filepath.Join(s.DataDir, "osu") }

func (s Store) Read(ctx context.Context, bm sqlc.Beatmap) ([]byte, error) {
	if bm.ID <= 0 {
		return nil, fmt.Errorf("osu file: beatmap %q has no online id", bm.Md5)
	}
	name := strconv.Itoa(int(bm.ID)) + ".osu"
	if root, err := os.OpenRoot(s.osuFileDir()); err == nil {
		data, err := root.ReadFile(name)
		root.Close()
		if err == nil && (bm.Md5 == "" || md5Matches(data, bm.Md5)) {
			return data, nil
		}
	}

	data, err := s.downloadOsuFile(ctx, bm.ID)
	if err != nil {
		return nil, err
	}
	if bm.Md5 != "" && !md5Matches(data, bm.Md5) {
		return nil, fmt.Errorf("osu file %d: md5 mismatch, want %s", bm.ID, bm.Md5)
	}
	if err := s.cacheOsuFile(name, data); err != nil {
		s.Logger.Warn("caching .osu file failed", "beatmap_id", bm.ID, "err", err)
	}
	return data, nil
}

func (s Store) downloadOsuFile(ctx context.Context, id int32) ([]byte, error) {
	if s.BaseURL == "" {
		return nil, errors.New("osu file: no official osu! URL configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	u := strings.TrimRight(s.BaseURL, "/") + "/osu/" + strconv.Itoa(int(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "bonsai")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("osu file %d: status %d", id, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxOsuFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxOsuFileSize {
		return nil, fmt.Errorf("osu file %d: larger than %d bytes", id, maxOsuFileSize)
	}
	return data, nil
}

func (s Store) cacheOsuFile(name string, data []byte) error {
	return WriteFileAtomic(s.osuFileDir(), name, data)
}

func WriteFileAtomic(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := filepath.Base(tmp.Name())
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = root.Rename(tmpName, name)
	}
	if werr != nil {
		_ = root.Remove(tmpName)
	}
	return werr
}

func md5Matches(data []byte, want string) bool {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:]) == strings.ToLower(want)
}
