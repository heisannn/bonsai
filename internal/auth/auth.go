// Package auth holds user privileges, name normalisation, password hashing
// and in-game registration validation.
package auth

import (
	"crypto/md5"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/heisannn/bonsai/internal/impersonate"
)

// Privileges is the bitmask stored in users.privileges.
type Privileges int32

const (
	PrivUnrestricted Privileges = 1 << iota // not restricted; visible on leaderboards
	PrivVerified                            // has logged in at least once
	PrivSupporter
	PrivNominator
	PrivModerator
	PrivAdmin
	PrivDeveloper
	PrivOwner
)

// Has reports whether every bit in want is set.
func (p Privileges) Has(want Privileges) bool { return p&want == want }

// Privileges as the osu! client understands them (bancho PRIVILEGES packet).
const (
	ClientPlayer    int32 = 1
	ClientModerator int32 = 2
	ClientSupporter int32 = 4
	ClientOwner     int32 = 8
	ClientDeveloper int32 = 16
)

// ClientPrivileges maps server privileges to the client bitmask.
func (p Privileges) ClientPrivileges() int32 {
	var c int32
	if p.Has(PrivUnrestricted) {
		c |= ClientPlayer | ClientSupporter // everyone gets supporter features
	}
	if p&(PrivModerator|PrivAdmin) != 0 {
		c |= ClientModerator
	}
	if p.Has(PrivDeveloper) {
		c |= ClientDeveloper
	}
	if p.Has(PrivOwner) {
		c |= ClientOwner
	}
	return c
}

// SafeName is the lookup key for a username: trimmed, lowercased, spaces as '_'.
func SafeName(name string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), " ", "_")
}

// MD5Hex returns the lowercase hex MD5 of s, as the osu! client sends passwords.
func MD5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// HashPasswordPlain hashes a plaintext password for storage. The stored hash
// is bcrypt over the password's MD5 hex, because the client logs in with the
// MD5 only.
func HashPasswordPlain(plain string) (string, error) {
	return hashMD5(MD5Hex(plain), bcrypt.DefaultCost)
}

// HashPasswordMD5 hashes a client-supplied password MD5 for storage.
func HashPasswordMD5(md5Hex string) (string, error) {
	return hashMD5(strings.ToLower(md5Hex), bcrypt.DefaultCost)
}

func hashMD5(md5Hex string, cost int) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(md5Hex), cost)
	return string(h), err
}

// VerifyPasswordMD5 checks a client-supplied password MD5 against a stored hash.
func VerifyPasswordMD5(md5Hex, bcryptHash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(bcryptHash), []byte(strings.ToLower(md5Hex))) == nil
}

// DisallowedNames and DisallowedPasswords are rejected at registration.
// Names compare by SafeName; passwords compare lowercased.
var (
	DisallowedNames     = []string{"peppy", "bancho", "banchobot", "bonsaibot", "mrekk", "vaxei", "btmc", "cookiezi"}
	DisallowedPasswords = []string{"password", "abc123", "12345678", "123456789", "qwertyuiop", "11111111"}
)

// Messages returned by ValidateRegistration; the client shows them verbatim.
const (
	MsgUsernameLength    = "Must be 2-15 characters in length."
	MsgUsernameMixed     = `May contain "_" and " ", but not both.`
	MsgUsernameBanned    = "Disallowed username; pick another."
	MsgUsernameTaken     = "Username already taken by another player."
	MsgEmailSyntax       = "Invalid email syntax."
	MsgEmailTaken        = "Email already taken by another player."
	MsgPasswordLength    = "Must be 8-32 characters in length."
	MsgPasswordUnique    = "Must have more than 3 unique characters."
	MsgPasswordTooSimple = "That password was deemed too simple."
)

var (
	// Python's \w is Unicode-aware; Go's is ASCII-only, so spell it out.
	usernameRe = regexp.MustCompile(`^[\p{L}\p{N}_ \[\]-]{2,15}$`)
	emailRe    = regexp.MustCompile(`^[^@\s]{1,200}@[^@\s\.]{1,30}(?:\.[^@\.\s]{2,24})+$`)
)

// RegistrationErrors lists failed rules per form field.
type RegistrationErrors struct {
	Username  []string
	UserEmail []string
	Password  []string
}

// Empty reports whether validation passed.
func (e RegistrationErrors) Empty() bool {
	return len(e.Username) == 0 && len(e.UserEmail) == 0 && len(e.Password) == 0
}

// UsernameNeedsLookup reports whether username passes the rules checked
// before the "already taken" lookup.
func UsernameNeedsLookup(username string) bool {
	return len(validateUsernameShape(username)) == 0
}

// EmailNeedsLookup reports whether email is syntactically valid, which is
// when the "already taken" lookup applies.
func EmailNeedsLookup(email string) bool { return emailRe.MatchString(email) }

// ValidateRegistration applies the in-game registration rules. existsUsername
// and existsEmail are the results of the uniqueness lookups; they only count
// when UsernameNeedsLookup / EmailNeedsLookup hold.
func ValidateRegistration(username, email, password string, existsUsername, existsEmail bool) RegistrationErrors {
	var e RegistrationErrors

	e.Username = validateUsernameShape(username)
	if len(e.Username) == 0 && existsUsername {
		e.Username = append(e.Username, MsgUsernameTaken)
	}

	if !emailRe.MatchString(email) {
		e.UserEmail = append(e.UserEmail, MsgEmailSyntax)
	} else if existsEmail {
		e.UserEmail = append(e.UserEmail, MsgEmailTaken)
	}

	e.Password = ValidatePassword(password)
	return e
}

// ValidatePassword returns the policy messages password violates, or nil.
func ValidatePassword(password string) []string {
	var msgs []string
	if n := utf8.RuneCountInString(password); n < 8 || n > 32 {
		msgs = append(msgs, MsgPasswordLength)
	}
	if uniqueRunes(password) <= 3 {
		msgs = append(msgs, MsgPasswordUnique)
	}
	if slices.Contains(DisallowedPasswords, strings.ToLower(password)) {
		msgs = append(msgs, MsgPasswordTooSimple)
	}
	return msgs
}

func validateUsernameShape(username string) []string {
	var msgs []string
	if !usernameRe.MatchString(username) {
		msgs = append(msgs, MsgUsernameLength)
	}
	if strings.Contains(username, "_") && strings.Contains(username, " ") {
		msgs = append(msgs, MsgUsernameMixed)
	}
	safe := SafeName(username)
	if strings.HasPrefix(safe, impersonate.Prefix) ||
		slices.ContainsFunc(DisallowedNames, func(n string) bool { return SafeName(n) == safe }) {
		msgs = append(msgs, MsgUsernameBanned)
	}
	return msgs
}

func uniqueRunes(s string) int {
	seen := map[rune]struct{}{}
	for _, r := range s {
		seen[r] = struct{}{}
	}
	return len(seen)
}
