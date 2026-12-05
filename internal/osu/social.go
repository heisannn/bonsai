package osu

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// GetFriends handles GET /web/osu-getfriends.php.
func (s *Server) GetFriends(c *echo.Context, params osuapi.GetFriendsParams) error {
	user, ok, err := s.authOr401(c, params.U, params.H)
	if !ok {
		return err
	}
	ids, err := s.q.ListFriendIDs(c.Request().Context(), user.ID)
	if err != nil {
		return err
	}
	return text(c, joinInts(ids))
}

// GetFavourites handles GET /web/osu-getfavourites.php.
func (s *Server) GetFavourites(c *echo.Context, params osuapi.GetFavouritesParams) error {
	user, ok, err := s.authOr401(c, params.U, params.H)
	if !ok {
		return err
	}
	ids, err := s.q.ListFavouriteSetIDs(c.Request().Context(), user.ID)
	if err != nil {
		return err
	}
	return text(c, joinInts(ids))
}

// AddFavourite handles GET /web/osu-addfavourite.php.
func (s *Server) AddFavourite(c *echo.Context, params osuapi.AddFavouriteParams) error {
	user, ok, err := s.authOr401(c, params.U, params.H)
	if !ok {
		return err
	}
	n, err := s.q.AddFavourite(c.Request().Context(), sqlc.AddFavouriteParams{UserID: user.ID, SetID: int32(params.A)})
	if err != nil {
		return err
	}
	if n == 0 {
		return text(c, "You've already favourited this beatmap!")
	}
	return text(c, "Added favourite!")
}

// Comment handles POST /web/osu-comment.php.
func (s *Server) Comment(c *echo.Context) error {
	user, ok, err := s.authOr401(c, c.FormValue("u"), c.FormValue("p"))
	if !ok {
		return err
	}
	ctx := c.Request().Context()
	mapID, err1 := strconv.ParseInt(c.FormValue("b"), 10, 64)
	setID, err2 := strconv.ParseInt(c.FormValue("s"), 10, 64)
	scoreID, err3 := strconv.ParseInt(c.FormValue("r"), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return c.String(http.StatusBadRequest, "invalid b, s or r")
	}

	switch osuapi.CommentFormA(c.FormValue("a")) {
	case osuapi.Get:
		rows, err := s.q.ListComments(ctx, sqlc.ListCommentsParams{ScoreID: scoreID, MapID: mapID, SetID: setID})
		if err != nil {
			return err
		}
		lines := make([]string, len(rows))
		for i, row := range rows {
			var format string
			switch priv := auth.Privileges(row.UserPrivileges); {
			case priv.Has(auth.PrivNominator):
				format = "bat"
			case priv.Has(auth.PrivSupporter):
				format = "supporter"
			}
			if row.Comment.Colour != "" {
				format += "|" + row.Comment.Colour
			}
			lines[i] = strings.Join([]string{
				pyFloat(float64(row.Comment.TimeMs)), row.Comment.TargetType, format, row.Comment.Comment,
			}, "\t")
		}
		return text(c, strings.Join(lines, "\n"))

	case osuapi.Post:
		var targetID int64
		target := osuapi.CommentFormTarget(c.FormValue("target"))
		switch target {
		case osuapi.Song:
			targetID = setID
		case osuapi.Map:
			targetID = mapID
		case osuapi.Replay:
			targetID = scoreID
		default:
			return c.String(http.StatusBadRequest, "invalid target")
		}
		start, err := strconv.ParseInt(c.FormValue("starttime"), 10, 32)
		comment := c.FormValue("comment")
		if err != nil || comment == "" || len([]rune(comment)) > 80 {
			return c.String(http.StatusBadRequest, "invalid starttime or comment")
		}
		// Coloured comments are a supporter perk.
		var colour string
		if f := c.FormValue("f"); len(f) == 6 && auth.Privileges(user.Privileges).Has(auth.PrivSupporter) {
			colour = f
		}
		_, err = s.q.CreateComment(ctx, sqlc.CreateCommentParams{
			TargetID:   targetID,
			TargetType: string(target),
			UserID:     user.ID,
			TimeMs:     int32(start),
			Comment:    comment,
			Colour:     colour,
		})
		if err != nil {
			return err
		}
		return c.NoContent(http.StatusOK)
	}
	return c.String(http.StatusBadRequest, "invalid a")
}

// MarkAsRead handles GET /web/osu-markasread.php.
func (s *Server) MarkAsRead(c *echo.Context, params osuapi.MarkAsReadParams) error {
	user, ok, err := s.authOr401(c, params.U, params.H)
	if !ok {
		return err
	}
	name := decodeName(params.Channel)
	if name == "" {
		return c.NoContent(http.StatusOK)
	}
	ctx := c.Request().Context()
	from, err := s.q.GetUserBySafeName(ctx, auth.SafeName(name))
	if isNotFound(err) {
		return c.NoContent(http.StatusOK)
	}
	if err != nil {
		return err
	}
	if err := s.q.MarkDirectMessagesRead(ctx, sqlc.MarkDirectMessagesReadParams{ToID: user.ID, FromID: from.ID}); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}
