package webapi

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// GetScore handles GET /api/v2/scores/{score}.
func (s *Server) GetScore(c *echo.Context, id api.ScorePathParam) error {
	row, found, err := s.visibleScore(c, id)
	if err != nil || !found {
		return err
	}
	return c.JSON(http.StatusOK, s.localScoreJSON(row.Score, row.Beatmap, &row.Beatmapset, &row.User))
}

// visibleScore loads a score whose player the viewer may see. When found is
// false the 404 has already been written.
func (s *Server) visibleScore(c *echo.Context, id int64) (row sqlc.GetScoreWithDetailsRow, found bool, err error) {
	row, err = s.q.GetScoreWithDetails(c.Request().Context(), id)
	if isNotFound(err) {
		return row, false, notFound(c)
	}
	if err != nil {
		return row, false, err
	}
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return row, false, err
	}
	if !canSee(viewer, row.User) {
		return row, false, notFound(c)
	}
	return row, true, nil
}

// DownloadScoreReplay handles GET /api/v2/scores/{score}/download. The osu
// service stores only the uploaded LZMA frames; the .osr header is rebuilt
// from the score row.
func (s *Server) DownloadScoreReplay(c *echo.Context, id api.ScorePathParam) error {
	row, found, err := s.visibleScore(c, id)
	if err != nil || !found {
		return err
	}
	root, err := os.OpenRoot(filepath.Join(s.cfg.DataDir, "replays"))
	if errors.Is(err, fs.ErrNotExist) {
		return notFound(c)
	}
	if err != nil {
		return err
	}
	defer root.Close()
	frames, err := root.ReadFile(strconv.FormatInt(row.Score.ID, 10) + ".osr")
	if errors.Is(err, fs.ErrNotExist) {
		return notFound(c)
	}
	if err != nil {
		return err
	}

	sc, u := row.Score, row.User
	_, rulesetID := modeToRuleset(sc.Mode)
	data := EncodeOSR(OSRHeader{
		Mode:          uint8(rulesetID),
		Version:       osrVersion,
		MapMD5:        sc.MapMd5,
		PlayerName:    u.Name,
		ReplayMD5:     replayMD5(sc, u.Name),
		N300:          clampU16(sc.N300),
		N100:          clampU16(sc.N100),
		N50:           clampU16(sc.N50),
		NGeki:         clampU16(sc.Ngeki),
		NKatu:         clampU16(sc.Nkatu),
		NMiss:         clampU16(sc.Nmiss),
		Score:         int32(min(max(sc.Score, 0), math.MaxInt32)),
		MaxCombo:      clampU16(sc.MaxCombo),
		Perfect:       sc.Perfect,
		Mods:          sc.Mods,
		PlayedAt:      sc.PlayedAt,
		OnlineScoreID: sc.ID,
	}, frames)

	name := fmt.Sprintf("replay-%s_%d_%d.osr", rulesetName(sc.Mode), row.Beatmap.ID, sc.ID)
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	return c.Blob(http.StatusOK, "application/x-osu-replay", data)
}

// clampU16 fits a stored count into the .osr header's uint16 field.
func clampU16(n int32) uint16 { return uint16(min(max(n, 0), math.MaxUint16)) }

func rulesetName(mode int16) string {
	r, _ := modeToRuleset(mode)
	return string(r)
}

// replayMD5 is the checksum bancho.py writes into served replays.
func replayMD5(sc sqlc.Score, playerName string) string {
	perfect := "False"
	if sc.Perfect {
		perfect = "True"
	}
	s := fmt.Sprintf("%dp%do%do%dt%da%sr%de%sy%so%du0%dTrue",
		sc.N100+sc.N300, sc.N50, sc.Ngeki, sc.Nkatu, sc.Nmiss, sc.MapMd5, sc.MaxCombo, perfect, playerName,
		sc.Score, sc.Mods)
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}
