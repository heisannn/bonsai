package webapi

import (
	"errors"
	"image"
	_ "image/gif"  // register GIF for image.DecodeConfig
	_ "image/jpeg" // register JPEG for image.DecodeConfig
	_ "image/png"  // register PNG for image.DecodeConfig
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/impersonate"
)

const (
	maxAvatarBytes = 4 << 20
	multipartSlack = 64 << 10
	maxAvatarSide  = 4096
)

// avatarSuffixes are the file names the avatars service looks up, in order.
var avatarSuffixes = []string{"", ".png", ".jpg", ".gif", ".jpeg", ".jfif"}

var avatarExt = map[string]string{"png": ".png", "jpeg": ".jpg", "gif": ".gif"}

func payloadTooLarge(c *echo.Context) error {
	return errorJSON(c, http.StatusRequestEntityTooLarge, "avatar must be at most 4 MiB")
}

func (s *Server) avatarDir() string { return filepath.Join(s.cfg.DataDir, "avatars") }

// UploadAvatar handles PUT /api/v2/bonsai/me/avatar. The image is checked
// by its decoded header, not its name or declared type, and replaces every
// earlier avatar file of the user.
func (s *Server) UploadAvatar(c *echo.Context) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	req := c.Request()
	if mt, _, err := mime.ParseMediaType(req.Header.Get("Content-Type")); err != nil || mt != "multipart/form-data" {
		return errorJSON(c, http.StatusUnsupportedMediaType, "content type must be multipart/form-data")
	}
	req.Body = http.MaxBytesReader(c.Response(), req.Body, maxAvatarBytes+multipartSlack)
	// net/http removes the form's temp files once the handler returns.
	file, header, err := req.FormFile("avatar")
	if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
		return payloadTooLarge(c)
	}
	if err != nil {
		return badRequest(c, "avatar file is required")
	}
	defer file.Close()
	if header.Size == 0 {
		return badRequest(c, "avatar file is required")
	}
	if header.Size > maxAvatarBytes {
		return payloadTooLarge(c)
	}
	cfg, format, err := image.DecodeConfig(file)
	ext, ok := avatarExt[format]
	if err != nil || !ok {
		return errorJSON(c, http.StatusUnsupportedMediaType, "avatar must be a PNG, JPEG or GIF image")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxAvatarSide || cfg.Height > maxAvatarSide {
		return badRequest(c, "avatar must be at most 4096x4096 pixels")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := s.writeAvatar(viewer.ID, ext, file); err != nil {
		return err
	}
	return c.JSON(http.StatusOK, api.AvatarResponse{AvatarUrl: s.avatarURL(viewer.ID)})
}

// writeAvatar stores r as {userID}{ext} through a rename, so the avatars
// service never serves a partial file, then drops the user's other files.
func (s *Server) writeAvatar(userID int32, ext string, r io.Reader) error {
	dir := s.avatarDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	name := strconv.Itoa(int(userID))
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name+ext)); err != nil {
		return err
	}
	return s.removeAvatars(userID, name+ext)
}

// removeAvatars deletes every avatar file of userID except the one named keep.
func (s *Server) removeAvatars(userID int32, keep string) error {
	name := strconv.Itoa(int(userID))
	for _, suf := range avatarSuffixes {
		if name+suf == keep {
			continue
		}
		if err := os.Remove(filepath.Join(s.avatarDir(), name+suf)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// DeleteAvatar handles DELETE /api/v2/bonsai/me/avatar.
func (s *Server) DeleteAvatar(c *echo.Context) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	if err := s.removeAvatars(viewer.ID, ""); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// ChangePassword handles PUT /api/v2/bonsai/me/password. Every other web
// session of the user ends; the caller's stays.
func (s *Server) ChangePassword(c *echo.Context) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	if isImpersonation(*viewer) {
		return errorJSON(c, http.StatusForbidden, "impersonation accounts have no password")
	}
	var req api.ChangePasswordRequest
	if err := c.Bind(&req); err != nil {
		return badRequest(c, "invalid request body")
	}
	if !auth.VerifyPasswordMD5(auth.MD5Hex(req.CurrentPassword), viewer.PwBcrypt) {
		return errorJSON(c, http.StatusUnprocessableEntity, "current password is incorrect")
	}
	if msgs := auth.ValidatePassword(req.NewPassword); len(msgs) > 0 {
		return errorJSON(c, http.StatusUnprocessableEntity, strings.Join(msgs, " "))
	}
	hash, err := auth.HashPasswordPlain(req.NewPassword)
	if err != nil {
		return err
	}
	token, _ := sessionToken(c)
	ctx := c.Request().Context()
	err = s.inTx(ctx, func(q sqlc.Querier) error {
		if err := q.UpdateUserPassword(ctx, sqlc.UpdateUserPasswordParams{ID: viewer.ID, PwBcrypt: hash}); err != nil {
			return err
		}
		return q.DeleteOtherWebSessionsByUser(ctx, sqlc.DeleteOtherWebSessionsByUserParams{
			UserID: viewer.ID, TokenHash: hashToken(token),
		})
	})
	if err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// SyncImpersonation handles POST /api/v2/bonsai/me/impersonation/sync.
func (s *Server) SyncImpersonation(c *echo.Context, params api.SyncImpersonationParams) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	if !isImpersonation(*viewer) {
		return badRequest(c, "account is not an impersonation account")
	}
	if !s.official.Configured() {
		return errorJSON(c, http.StatusServiceUnavailable, "osu! API is not configured")
	}
	ruleset := api.Osu
	if params.Mode != nil {
		ruleset = *params.Mode
	}
	mode, ok := toMode(ruleset, nil)
	if !ok {
		return badRequest(c, "invalid mode")
	}
	ctx := c.Request().Context()
	if err := impersonate.SyncMode(ctx, s.q, s.official, s.logger, viewer.ID, *viewer.BanchoUserID, mode, nil); err != nil {
		s.logger.Warn("sync impersonation", "user_id", viewer.ID, "mode", mode, "err", err)
		return errorJSON(c, http.StatusServiceUnavailable, "osu! API request failed")
	}
	out, err := s.userExtended(ctx, *viewer, mode)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, out)
}
