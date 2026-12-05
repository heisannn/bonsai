package osu

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// GetBeatmapInfo handles POST /web/osu-getbeatmapinfo.php.
func (s *Server) GetBeatmapInfo(c *echo.Context, params osuapi.GetBeatmapInfoParams) error {
	ctx := c.Request().Context()
	user, sess, err := s.authenticatePlayer(ctx, params.U, params.H)
	if errors.Is(err, errUnauthorized) {
		return c.NoContent(http.StatusUnauthorized)
	}
	if err != nil {
		return err
	}
	// Grades are shown for the mode the player has selected, which may be a
	// convert of the map's own mode.
	mode := sess.Mode
	if mode < 0 || mode >= 4 {
		mode = 0
	}
	// The body is JSON whatever Content-Type the client claims.
	raw, err := io.ReadAll(c.Request().Body)
	if err != nil {
		return err
	}
	var body struct {
		Filenames *[]string
		Ids       *[]int
	}
	if json.Unmarshal(raw, &body) != nil || body.Filenames == nil || body.Ids == nil {
		return c.NoContent(http.StatusBadRequest)
	}

	maps, err := s.q.ListBeatmapsByFilenames(ctx, *body.Filenames)
	if err != nil {
		return err
	}
	byName := make(map[string]sqlc.Beatmap, len(maps))
	for _, bm := range maps {
		if prev, dup := byName[bm.Filename]; !dup || bm.LastUpdate.After(prev.LastUpdate) {
			byName[bm.Filename] = bm
		}
	}

	var lines []string
	for i, name := range *body.Filenames {
		bm, found := byName[name]
		if !found {
			continue
		}
		apiStatus, ok := osuAPIStatus(bm.Status)
		if !ok {
			continue
		}
		grades := [4]string{"N", "N", "N", "N"}
		best, err := s.q.GetBestScore(ctx, sqlc.GetBestScoreParams{UserID: user.ID, MapMd5: bm.Md5, Mode: mode})
		switch {
		case err == nil:
			grades[mode] = best.Grade
		case !isNotFound(err):
			return err
		}
		lines = append(lines, fmt.Sprintf("%d|%d|%d|%s|%d|%s", i, bm.ID, bm.SetID, bm.Md5, apiStatus, strings.Join(grades[:], "|")))
	}
	return text(c, strings.Join(lines, "\n"))
}

// RateBeatmap handles GET /web/osu-rate.php.
func (s *Server) RateBeatmap(c *echo.Context, params osuapi.RateBeatmapParams) error {
	ctx := c.Request().Context()
	user, _, err := s.authenticatePlayer(ctx, params.U, params.P)
	if errors.Is(err, errUnauthorized) {
		return c.String(http.StatusUnauthorized, "auth fail")
	}
	if err != nil {
		return err
	}

	alreadyVoted := func() error {
		avg, err := s.q.GetAverageRating(ctx, params.C)
		if err != nil {
			return err
		}
		return text(c, "alreadyvoted\n"+pyFloat(avg))
	}

	if params.V == nil {
		bm, err := s.beatmapByMD5(ctx, params.C)
		if isNotFound(err) {
			return text(c, "no exist")
		}
		if err != nil {
			return err
		}
		if bm.Status < statusRanked {
			return text(c, "not ranked")
		}
		rated, err := s.q.HasRated(ctx, sqlc.HasRatedParams{UserID: user.ID, MapMd5: params.C})
		if err != nil {
			return err
		}
		if !rated {
			return text(c, "ok")
		}
		return alreadyVoted()
	}

	if *params.V < 1 || *params.V > 10 {
		return c.String(http.StatusBadRequest, "rating must be 1-10")
	}
	if err := s.q.UpsertRating(ctx, sqlc.UpsertRatingParams{UserID: user.ID, MapMd5: params.C, Rating: int16(*params.V)}); err != nil {
		return err
	}
	return alreadyVoted()
}

// GetUpdatedBeatmap handles GET /web/maps/{map_filename}.
func (s *Server) GetUpdatedBeatmap(c *echo.Context, _ string, params osuapi.GetUpdatedBeatmapParams) error {
	if params.Host == "osu.ppy.sh" {
		return text(c, "bancho.py only supports the -devserver connection method")
	}
	return c.Redirect(http.StatusMovedPermanently, s.cfg.OfficialOsuURL+c.Request().URL.EscapedPath())
}

// DifficultyRating handles POST /difficulty-rating.
func (s *Server) DifficultyRating(c *echo.Context) error {
	return c.Redirect(http.StatusTemporaryRedirect, s.cfg.OfficialOsuURL+"/difficulty-rating")
}
