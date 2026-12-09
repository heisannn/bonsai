package webapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

const (
	sessionCookie = "bonsai_session"
	sessionTTL    = 30 * 24 * time.Hour
	// touchInterval bounds how stale web_sessions.last_seen_at may get.
	touchInterval = time.Hour
)

// allModes is every stored mode a new account gets a user_stats row for.
var allModes = []int16{0, 1, 2, 3, 4, 5, 6, 7, 8}

// dummyHash is checked when a login names no usable account, so the response
// takes as long as a wrong password and does not reveal whether the name exists.
var dummyHash = sync.OnceValue(func() string {
	h, err := auth.HashPasswordPlain("bonsai timing equalizer")
	if err != nil {
		panic(err)
	}
	return h
})

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// sessionToken reads the session token from the cookie, then from a Bearer
// Authorization header. fromCookie reports which one it came from.
func sessionToken(c *echo.Context) (token string, fromCookie bool) {
	if ck, err := c.Cookie(sessionCookie); err == nil && ck.Value != "" {
		return ck.Value, true
	}
	if token, ok := strings.CutPrefix(c.Request().Header.Get("Authorization"), "Bearer "); ok {
		return strings.TrimSpace(token), false
	}
	return "", false
}

// resolveAuth returns the logged-in user, or nil when the request carries no
// valid session. Only database failures are errors. A session past half its
// lifetime slides forward by sessionTTL; otherwise last_seen_at is refreshed
// at most every touchInterval.
func (s *Server) resolveAuth(c *echo.Context) (*sqlc.User, error) {
	token, fromCookie := sessionToken(c)
	if token == "" {
		return nil, nil
	}
	ctx := c.Request().Context()
	row, err := s.q.GetWebSession(ctx, hashToken(token))
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	ws := row.WebSession
	var extended *time.Time
	if ws.ExpiresAt.Sub(now) < sessionTTL/2 {
		e := now.Add(sessionTTL)
		extended = &e
	}
	if extended != nil || now.Sub(ws.LastSeenAt) >= touchInterval {
		if err := s.q.TouchWebSession(ctx, sqlc.TouchWebSessionParams{TokenHash: ws.TokenHash, ExpiresAt: extended}); err != nil {
			return nil, err
		}
		if extended != nil && fromCookie {
			c.SetCookie(s.sessionCookie(token, *extended, int(sessionTTL/time.Second)))
		}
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
		Secure:   s.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	}
}

// createSession stores a new web session for userID through q and returns the
// cookie carrying its token.
func (s *Server) createSession(ctx context.Context, q sqlc.Querier, userID int32) (*http.Cookie, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := s.now().Add(sessionTTL)
	if _, err := q.CreateWebSession(ctx, sqlc.CreateWebSessionParams{
		TokenHash: hashToken(token), UserID: userID, ExpiresAt: expires,
	}); err != nil {
		return nil, err
	}
	return s.sessionCookie(token, expires, int(sessionTTL/time.Second)), nil
}

// CleanupExpiredSessions deletes expired web sessions.
func (s *Server) CleanupExpiredSessions(ctx context.Context) (int64, error) {
	return s.q.DeleteExpiredWebSessions(ctx)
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
		return registrationError(c, errs)
	}

	hash, err := auth.HashPasswordPlain(req.Password)
	if err != nil {
		return err
	}
	var u sqlc.User
	var cookie *http.Cookie
	err = s.inTx(ctx, func(q sqlc.Querier) error {
		var err error
		u, err = q.CreateUser(ctx, sqlc.CreateUserParams{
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
		if err := q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: u.ID, Modes: allModes}); err != nil {
			return err
		}
		cookie, err = s.createSession(ctx, q, u.ID)
		return err
	})
	// A concurrent registration can take the name or email between the
	// lookup and the insert.
	if taken, ok := uniqueViolation(err); ok {
		return registrationError(c, taken)
	}
	if err != nil {
		return err
	}
	c.SetCookie(cookie)
	out, err := s.userExtended(ctx, u, 0)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, out)
}

// uniqueViolation maps a users unique-constraint error to the form error it means.
func uniqueViolation(err error) (auth.RegistrationErrors, bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return auth.RegistrationErrors{}, false
	}
	switch pgErr.ConstraintName {
	case "users_safe_name_key":
		return auth.RegistrationErrors{Username: []string{auth.MsgUsernameTaken}}, true
	case "users_email_key":
		return auth.RegistrationErrors{UserEmail: []string{auth.MsgEmailTaken}}, true
	}
	return auth.RegistrationErrors{}, false
}

func registrationError(c *echo.Context, errs auth.RegistrationErrors) error {
	var body api.RegistrationErrorResponse
	body.FormError.User.Username = nonEmpty(errs.Username)
	body.FormError.User.UserEmail = nonEmpty(errs.UserEmail)
	body.FormError.User.Password = nonEmpty(errs.Password)
	return c.JSON(http.StatusUnprocessableEntity, body)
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
// accounts have no password of their own, so they cannot log in here. A
// session cookie already on the request is replaced.
func (s *Server) LoginWebAccount(c *echo.Context) error {
	var req api.LoginRequest
	if err := c.Bind(&req); err != nil {
		return badRequest(c, "invalid request body")
	}
	ctx := c.Request().Context()
	u, err := s.q.GetUserBySafeName(ctx, auth.SafeName(req.Username))
	if err != nil && !isNotFound(err) {
		return err
	}
	passwordMD5 := auth.MD5Hex(req.Password)
	if err != nil || u.BanchoUserID != nil {
		auth.VerifyPasswordMD5(passwordMD5, dummyHash())
		return unauthorized(c)
	}
	if !auth.VerifyPasswordMD5(passwordMD5, u.PwBcrypt) {
		return unauthorized(c)
	}
	if old, err := c.Cookie(sessionCookie); err == nil && old.Value != "" {
		if err := s.q.DeleteWebSession(ctx, hashToken(old.Value)); err != nil {
			return err
		}
	}
	cookie, err := s.createSession(ctx, s.q, u.ID)
	if err != nil {
		return err
	}
	c.SetCookie(cookie)
	out, err := s.userExtended(ctx, u, 0)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, out)
}

// LogoutWebAccount handles POST /api/v2/bonsai/auth/logout. It ends the
// session named by the cookie or the Bearer token.
func (s *Server) LogoutWebAccount(c *echo.Context) error {
	token, fromCookie := sessionToken(c)
	if token == "" {
		return unauthorized(c)
	}
	if err := s.q.DeleteWebSession(c.Request().Context(), hashToken(token)); err != nil {
		return err
	}
	if fromCookie {
		c.SetCookie(s.sessionCookie("", time.Unix(0, 0), -1))
	}
	return c.NoContent(http.StatusNoContent)
}
