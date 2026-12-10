package webapi

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/ppy/ppytest"
)

// sessionFor opens a web session for u directly, for accounts that cannot
// log in with a password.
func (h *harness) sessionFor(u sqlc.User) string {
	h.t.Helper()
	ck, err := h.srv.createSession(h.t.Context(), h.db, u.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return ck.Name + "=" + ck.Value
}

func (h *harness) upload(session, field, filename string, data []byte, header ...string) response {
	h.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if field != "" {
		part, err := w.CreateFormFile(field, filename)
		if err != nil {
			h.t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			h.t.Fatal(err)
		}
	}
	w.Close()
	req := httptest.NewRequestWithContext(h.t.Context(), http.MethodPut, "/api/v2/bonsai/me/avatar", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if session != "" {
		req.Header.Set("Cookie", session)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	h.e.ServeHTTP(rec, req)
	return response{rec, h.t}
}

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeGIF(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black}), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func avatarFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestUploadAvatar(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.cfg.DataDir, "avatars")
	session := h.login("alice")

	h.mustStatus(h.upload("", "avatar", "a.png", encodePNG(t, 2, 2)), http.StatusUnauthorized)
	h.mustStatus(h.upload(session, "avatar", "a.png", encodePNG(t, 2, 2), "Origin", "https://evil.example"), http.StatusForbidden)
	h.mustStatus(h.do(http.MethodPut, "/api/v2/bonsai/me/avatar", `{}`, "Cookie", session), http.StatusUnsupportedMediaType)
	h.mustStatus(h.upload(session, "", "", nil), http.StatusBadRequest)
	h.mustStatus(h.upload(session, "avatar", "a.png", nil), http.StatusBadRequest)
	h.mustStatus(h.upload(session, "avatar", "a.png", []byte("not an image")), http.StatusUnsupportedMediaType)
	h.mustStatus(h.upload(session, "avatar", "a.png", encodePNG(t, 4097, 1)), http.StatusBadRequest)
	h.mustStatus(h.upload(session, "avatar", "a.png", make([]byte, maxAvatarBytes+1)), http.StatusRequestEntityTooLarge)
	h.mustStatus(h.upload(session, "avatar", "a.png", make([]byte, maxAvatarBytes+multipartSlack+1)), http.StatusRequestEntityTooLarge)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"3", "3.jpg", "3.jfif", "4.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	img := encodePNG(t, 4096, 4096)
	r := h.upload(session, "avatar", "whatever.gif", img)
	h.mustStatus(r, http.StatusOK)
	var out api.AvatarResponse
	r.decode(&out)
	if out.AvatarUrl != "https://a.example.com/3" {
		t.Fatalf("avatar_url = %q", out.AvatarUrl)
	}
	if got := avatarFiles(t, dir); !slices.Equal(got, []string{"3.png", "4.png"}) {
		t.Fatalf("files = %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "3.png")); !bytes.Equal(b, img) {
		t.Fatal("stored avatar differs from upload")
	}

	h.mustStatus(h.upload(session, "avatar", "a.png", encodeGIF(t)), http.StatusOK)
	if got := avatarFiles(t, dir); !slices.Equal(got, []string{"3.gif", "4.png"}) {
		t.Fatalf("files after gif = %v", got)
	}
}

func TestDeleteAvatar(t *testing.T) {
	h := newHarness(t)
	session := h.login("alice")
	h.mustStatus(h.do(http.MethodDelete, "/api/v2/bonsai/me/avatar", ""), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodDelete, "/api/v2/bonsai/me/avatar", "", "Cookie", session), http.StatusNoContent)

	dir := filepath.Join(h.cfg.DataDir, "avatars")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"3", "3.png", "3.gif", "3.jpeg", "33.png", "default.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.mustStatus(h.do(http.MethodDelete, "/api/v2/bonsai/me/avatar", "", "Cookie", session, "Origin", "https://evil.example"),
		http.StatusForbidden)
	h.mustStatus(h.do(http.MethodDelete, "/api/v2/bonsai/me/avatar", "", "Cookie", session), http.StatusNoContent)
	if got := avatarFiles(t, dir); !slices.Equal(got, []string{"33.png", "default.jpg"}) {
		t.Fatalf("files = %v", got)
	}
}

func TestChangePassword(t *testing.T) {
	h := newHarness(t)
	const path = "/api/v2/bonsai/me/password"
	body := func(current, next string) string {
		return `{"current_password":"` + current + `","new_password":"` + next + `"}`
	}
	const newPassword = "brand new secret"
	session, other := h.login("alice"), h.login("alice")
	bobSession := h.login("bob smith")

	h.mustStatus(h.do(http.MethodPut, path, body(testPassword, newPassword)), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodPut, path, body(testPassword, newPassword), "Cookie", session, "Content-Type", "text/plain"),
		http.StatusUnsupportedMediaType)
	h.mustStatus(h.do(http.MethodPut, path, `{`, "Cookie", session), http.StatusBadRequest)
	h.mustStatus(h.do(http.MethodPut, path, body(testPassword, newPassword), "Cookie", h.sessionFor(h.imp)), http.StatusForbidden)

	r := h.do(http.MethodPut, path, body("wrong password", newPassword), "Cookie", session)
	h.mustStatus(r, http.StatusUnprocessableEntity)
	var e api.ErrorResponse
	r.decode(&e)
	if e.Error != "current password is incorrect" {
		t.Fatalf("error = %q", e.Error)
	}
	r = h.do(http.MethodPut, path, body(testPassword, "aaaa"), "Cookie", session)
	h.mustStatus(r, http.StatusUnprocessableEntity)
	r.decode(&e)
	if e.Error != auth.MsgPasswordLength+" "+auth.MsgPasswordUnique {
		t.Fatalf("error = %q", e.Error)
	}

	h.mustStatus(h.do(http.MethodPut, path, body(testPassword, newPassword), "Cookie", session), http.StatusNoContent)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me", "", "Cookie", session), http.StatusOK)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me", "", "Cookie", other), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me", "", "Cookie", bobSession), http.StatusOK)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login", `{"username":"alice","password":"`+testPassword+`"}`),
		http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login", `{"username":"alice","password":"`+newPassword+`"}`),
		http.StatusOK)
}

func TestSyncImpersonation(t *testing.T) {
	h := newHarness(t)
	const path = "/api/v2/bonsai/me/impersonation/sync"
	imp := h.sessionFor(h.imp)

	h.mustStatus(h.do(http.MethodPost, path, ""), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodPost, path, "", "Cookie", h.login("alice")), http.StatusBadRequest)
	r := h.do(http.MethodPost, path, "", "Cookie", imp)
	h.mustStatus(r, http.StatusServiceUnavailable)
	var e api.ErrorResponse
	r.decode(&e)
	if e.Error != "osu! API is not configured" {
		t.Fatalf("error = %q", e.Error)
	}

	fake := ppytest.New(t) // knows no players, so the sync fails upstream
	h.srv.official = fake.Client()
	h.mustStatus(h.do(http.MethodPost, path+"?mode=catch", "", "Cookie", imp), http.StatusBadRequest)
	h.mustStatus(h.do(http.MethodPost, path, "", "Cookie", imp, "Origin", "https://evil.example"), http.StatusForbidden)
	r = h.do(http.MethodPost, path+"?mode=taiko", "", "Cookie", imp)
	h.mustStatus(r, http.StatusServiceUnavailable)
	if !slices.ContainsFunc(fake.Requests(), func(req string) bool { return strings.Contains(req, "/users/124493/taiko") }) {
		t.Fatalf("requests = %v", fake.Requests())
	}
}
