package webapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

const (
	sessionCookie = "bonsai_session"
	sessionTTL    = 30 * 24 * time.Hour
)

// allModes is every stored mode a new account gets a user_stats row for.
var allModes = []int16{0, 1, 2, 3, 4, 5, 6, 7, 8}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// sessionToken reads the session token from the cookie, then from a Bearer
// Authorization header.
func sessionToken(c *echo.Context) string {
	if ck, err := c.Cookie(sessionCookie); err == nil && ck.Value != "" {
		return ck.Value
	}
	if token, ok := strings.CutPrefix(c.Request().Header.Get("Authorization"), "Bearer "); ok {
		return strings.TrimSpace(token)
	}
	return ""
}

// resolveAuth returns the logged-in user, or nil when the request carries no
// valid session. Only database failures are errors.
func (s *Server) resolveAuth(c *echo.Context) (*sqlc.User, error) {
	token := sessionToken(c)
	if token == "" {
		return nil, nil
	}
	row, err := s.q.GetWebSession(c.Request().Context(), hashToken(token))
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.User, nil
}

func (s *Server) sessionCookie(value string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		Expires:  expires,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cfg.Domain != "localhost",
		SameSite: http.SameSiteLaxMode,
	}
}

// startSession stores a new web session for userID and sets its cookie.
func (s *Server) startSession(c *echo.Context, userID int32) error {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := s.now().Add(sessionTTL)
	if _, err := s.q.CreateWebSession(c.Request().Context(), sqlc.CreateWebSessionParams{
		TokenHash: hashToken(token), UserID: userID, ExpiresAt: expires,
	}); err != nil {
		return err
	}
	c.SetCookie(s.sessionCookie(token, expires, int(sessionTTL/time.Second)))
	return nil
}

// registerBody mirrors api.RegisterRequest with a plain string email, so a
// malformed address is a 422 form error rather than a decode failure.
type registerBody struct {
	Username  string `json:"username"`
	UserEmail string `json:"user_email"`
	Password  string `json:"password"`
}

// RegisterWebAccount handles POST /api/v2/bonsai/auth/register.
func (s *Server) RegisterWebAccount(c *echo.Context) error {
	var req registerBody
	if err := c.Bind(&req); err != nil {
		return badRequest(c, "invalid request body")
	}
	ctx := c.Request().Context()
	errs, err := s.validateRegistration(ctx, req)
	if err != nil {
		return err
	}
	if !errs.Empty() {
		var body api.RegistrationErrorResponse
		body.FormError.User.Username = nonEmpty(errs.Username)
		body.FormError.User.UserEmail = nonEmpty(errs.UserEmail)
		body.FormError.User.Password = nonEmpty(errs.Password)
		return c.JSON(http.StatusUnprocessableEntity, body)
	}

	hash, err := auth.HashPasswordPlain(req.Password)
	if err != nil {
		return err
	}
	u, err := s.q.CreateUser(ctx, sqlc.CreateUserParams{
		Name:       strings.TrimSpace(req.Username),
		SafeName:   auth.SafeName(req.Username),
		Email:      req.UserEmail,
		PwBcrypt:   hash,
		Privileges: int32(auth.PrivUnrestricted | auth.PrivVerified),
		Country:    "XX",
	})
	if err != nil {
		return err
	}
	if err := s.q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: u.ID, Modes: allModes}); err != nil {
		return err
	}
	if err := s.startSession(c, u.ID); err != nil {
		return err
	}
	out, err := s.userExtended(ctx, u, 0)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, out)
}

func (s *Server) validateRegistration(ctx context.Context, req registerBody) (auth.RegistrationErrors, error) {
	var nameTaken, emailTaken bool
	var err error
	if auth.UsernameNeedsLookup(req.Username) {
		if nameTaken, err = s.q.UsernameExists(ctx, auth.SafeName(req.Username)); err != nil {
			return auth.RegistrationErrors{}, err
		}
	}
	if auth.EmailNeedsLookup(req.UserEmail) {
		if emailTaken, err = s.q.EmailExists(ctx, req.UserEmail); err != nil {
			return auth.RegistrationErrors{}, err
		}
	}
	return auth.ValidateRegistration(req.Username, req.UserEmail, req.Password, nameTaken, emailTaken), nil
}

func nonEmpty(msgs []string) *[]string {
	if len(msgs) == 0 {
		return nil
	}
	return &msgs
}

// LoginWebAccount handles POST /api/v2/bonsai/auth/login. Impersonation
// accounts have no password of their own, so they cannot log in here.
func (s *Server) LoginWebAccount(c *echo.Context) error {
	var req api.LoginRequest
	if err := c.Bind(&req); err != nil {
		return badRequest(c, "invalid request body")
	}
	ctx := c.Request().Context()
	u, err := s.q.GetUserBySafeName(ctx, auth.SafeName(req.Username))
	if isNotFound(err) {
		return unauthorized(c)
	}
	if err != nil {
		return err
	}
	if u.BanchoUserID != nil || !auth.VerifyPasswordMD5(auth.MD5Hex(req.Password), u.PwBcrypt) {
		return unauthorized(c)
	}
	if err := s.startSession(c, u.ID); err != nil {
		return err
	}
	out, err := s.userExtended(ctx, u, 0)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, out)
}

// LogoutWebAccount handles POST /api/v2/bonsai/auth/logout.
func (s *Server) LogoutWebAccount(c *echo.Context) error {
	ck, err := c.Cookie(sessionCookie)
	if err != nil || ck.Value == "" {
		return unauthorized(c)
	}
	if err := s.q.DeleteWebSession(c.Request().Context(), hashToken(ck.Value)); err != nil {
		return err
	}
	c.SetCookie(s.sessionCookie("", time.Unix(0, 0), -1))
	return c.NoContent(http.StatusNoContent)
}
