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

const msgRegistrationDisabled = "In-game registration is disabled. Please register on the website."

// allModes are the user_stats rows every account starts with: vanilla 0-3,
// relax 4-7, autopilot 8-11.
var allModes = []int16{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}

func registrationError(username, email, password []string) osuapi.RegistrationFormError {
	var body osuapi.RegistrationFormError
	field := func(msgs []string) *[]string {
		if len(msgs) == 0 {
			return nil
		}
		return &[]string{strings.Join(msgs, "\n")}
	}
	body.FormError.User.Username = field(username)
	body.FormError.User.UserEmail = field(email)
	body.FormError.User.Password = field(password)
	return body
}

// RegisterAccount handles POST /users.
func (s *Server) RegisterAccount(c *echo.Context, _ osuapi.RegisterAccountParams) error {
	if s.cfg.DisallowIngameRegistration {
		return c.JSON(http.StatusBadRequest, registrationError(nil, nil, []string{msgRegistrationDisabled}))
	}
	username := c.FormValue("user[username]")
	email := c.FormValue("user[user_email]")
	password := c.FormValue("user[password]")
	check, err := strconv.Atoi(c.FormValue("check"))
	if username == "" || email == "" || password == "" || err != nil {
		return c.String(http.StatusBadRequest, "Missing required params")
	}

	ctx := c.Request().Context()
	var nameTaken, emailTaken bool
	if auth.UsernameNeedsLookup(username) {
		if nameTaken, err = s.q.UsernameExists(ctx, auth.SafeName(username)); err != nil {
			return err
		}
	}
	if auth.EmailNeedsLookup(email) {
		if emailTaken, err = s.q.EmailExists(ctx, email); err != nil {
			return err
		}
	}
	if v := auth.ValidateRegistration(username, email, password, nameTaken, emailTaken); !v.Empty() {
		return c.JSON(http.StatusBadRequest, registrationError(v.Username, v.UserEmail, v.Password))
	}
	if check != 0 {
		return text(c, "ok")
	}

	hash, err := auth.HashPasswordPlain(password)
	if err != nil {
		return err
	}
	user, err := s.q.CreateUser(ctx, sqlc.CreateUserParams{
		Name:       username,
		SafeName:   auth.SafeName(username),
		Email:      email,
		PwBcrypt:   hash,
		Privileges: int32(auth.PrivUnrestricted),
		Country:    "XX",
	})
	if err != nil {
		return err
	}
	if err := s.q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: user.ID, Modes: allModes}); err != nil {
		return err
	}
	s.logger.Info("registered account", "user_id", user.ID, "name", user.Name)
	return text(c, "ok")
}
