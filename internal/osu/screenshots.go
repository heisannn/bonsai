package osu

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
)

const maxScreenshotSize = 4 << 20

var (
	jpegMagic   = []byte{0xff, 0xd8, 0xff, 0xe0}
	jfifMarker  = []byte("JFIF\x00")
	pngMagic    = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	pngIENDTail = []byte{0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}
)

// imageExtension returns "jpeg" or "png" from the file's magic bytes, or ""
// when it is neither (Exif-only JPEGs are rejected, as in bancho.py).
func imageExtension(b []byte) string {
	switch {
	case bytes.HasPrefix(b, jpegMagic) && len(b) >= 11 && bytes.Equal(b[6:11], jfifMarker):
		return "jpeg"
	case len(b) >= 16 && bytes.HasPrefix(b, pngMagic) && bytes.HasSuffix(b, pngIENDTail):
		return "png"
	}
	return ""
}

func (s *Server) screenshotDir() string { return filepath.Join(s.cfg.DataDir, "screenshots") }

// UploadScreenshot handles POST /web/osu-screenshot.php.
func (s *Server) UploadScreenshot(c *echo.Context) error {
	_, ok, err := s.authOr401(c, c.FormValue("u"), c.FormValue("p"))
	if !ok {
		return err
	}
	fh, err := c.FormFile("ss")
	if err != nil {
		return c.String(http.StatusBadRequest, "Missing screenshot")
	}
	if fh.Size > maxScreenshotSize {
		return c.String(http.StatusBadRequest, "Screenshot file too large.")
	}
	f, err := fh.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxScreenshotSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxScreenshotSize {
		return c.String(http.StatusBadRequest, "Screenshot file too large.")
	}
	ext := imageExtension(data)
	if ext == "" {
		return c.String(http.StatusBadRequest, "Invalid file type")
	}

	if err := os.MkdirAll(s.screenshotDir(), 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.screenshotDir())
	if err != nil {
		return err
	}
	defer root.Close()
	for {
		var raw [6]byte
		rand.Read(raw[:])
		name := base64.RawURLEncoding.EncodeToString(raw[:]) + "." + ext
		out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		return text(c, name)
	}
}

// GetScreenshot handles GET /ss/{screenshot_id}.{extension}.
func (s *Server) GetScreenshot(c *echo.Context, screenshotId string, extension osuapi.GetScreenshotParamsExtension) error {
	notFound := func() error {
		return c.JSON(http.StatusNotFound, map[string]string{"status": "Screenshot not found."})
	}
	contentType := "image/png"
	switch extension {
	case osuapi.Png:
	case osuapi.Jpg, osuapi.Jpeg:
		contentType = "image/jpeg"
	default:
		return notFound()
	}
	root, err := os.OpenRoot(s.screenshotDir())
	if err != nil {
		return notFound()
	}
	defer root.Close()
	// os.Root refuses names that escape the directory.
	data, err := root.ReadFile(screenshotId + "." + string(extension))
	if err != nil {
		return notFound()
	}
	return c.Blob(http.StatusOK, contentType, data)
}
