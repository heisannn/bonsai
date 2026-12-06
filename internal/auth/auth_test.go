package auth

import (
	"reflect"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"  Cookiezi ": "cookiezi",
		"Some Body":   "some_body",
		"a_b":         "a_b",
		"ÄÖ X":        "äö_x",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPasswordRoundTrip(t *testing.T) {
	hash, err := HashPasswordPlain("Tr0ub4dor&3")
	if err != nil {
		t.Fatal(err)
	}
	md5 := MD5Hex("Tr0ub4dor&3")
	if !VerifyPasswordMD5(md5, hash) {
		t.Fatal("correct md5 rejected")
	}
	if !VerifyPasswordMD5(strings.ToUpper(md5), hash) {
		t.Fatal("uppercase md5 rejected")
	}
	if VerifyPasswordMD5(MD5Hex("wrong"), hash) {
		t.Fatal("wrong md5 accepted")
	}
	if VerifyPasswordMD5(md5, "not-a-hash") {
		t.Fatal("garbage hash accepted")
	}
	if MD5Hex("password") != "5f4dcc3b5aa765d61d8327deb882cf99" {
		t.Fatal("MD5Hex mismatch")
	}
}

func TestHashMD5Cost(t *testing.T) {
	h, err := hashMD5(MD5Hex("x"), bcrypt.MinCost)
	if err != nil || !VerifyPasswordMD5(MD5Hex("x"), h) {
		t.Fatalf("hashMD5 round trip failed: %v", err)
	}
}

func TestClientPrivileges(t *testing.T) {
	if got := PrivUnrestricted.ClientPrivileges(); got != ClientPlayer|ClientSupporter {
		t.Errorf("unrestricted = %d", got)
	}
	if got := Privileges(0).ClientPrivileges(); got != 0 {
		t.Errorf("restricted = %d", got)
	}
	if got := (PrivUnrestricted | PrivOwner | PrivDeveloper).ClientPrivileges(); got != ClientPlayer|ClientSupporter|ClientOwner|ClientDeveloper {
		t.Errorf("owner = %d", got)
	}
}

func TestValidateRegistration(t *testing.T) {
	const okPw = "Tr0ub4dor&3"
	cases := []struct {
		name                  string
		user, email, pw       string
		takenUser, takenEmail bool
		want                  RegistrationErrors
	}{
		{name: "valid", user: "cookie zi", email: "a@b.co", pw: okPw},
		{name: "valid unicode", user: "ユーザー", email: "a@b.co", pw: okPw},
		{name: "valid brackets", user: "[-a-]", email: "a@b.co", pw: okPw},
		{name: "too short", user: "a", email: "a@b.co", pw: okPw,
			want: RegistrationErrors{Username: []string{MsgUsernameLength}}},
		{name: "too long", user: strings.Repeat("a", 16), email: "a@b.co", pw: okPw,
			want: RegistrationErrors{Username: []string{MsgUsernameLength}}},
		{name: "bad char", user: "abc!", email: "a@b.co", pw: okPw,
			want: RegistrationErrors{Username: []string{MsgUsernameLength}}},
		{name: "mixed", user: "a_b c", email: "a@b.co", pw: okPw,
			want: RegistrationErrors{Username: []string{MsgUsernameMixed}}},
		{name: "disallowed", user: "Cookiezi", email: "a@b.co", pw: okPw,
			want: RegistrationErrors{Username: []string{MsgUsernameBanned}}},
		{name: "impersonation prefix", user: "Bancho_Heartz", email: "a@b.co", pw: okPw,
			want: RegistrationErrors{Username: []string{MsgUsernameBanned}}},
		{name: "taken", user: "someone", email: "a@b.co", pw: okPw, takenUser: true,
			want: RegistrationErrors{Username: []string{MsgUsernameTaken}}},
		{name: "taken ignored when shape invalid", user: "a", email: "a@b.co", pw: okPw, takenUser: true,
			want: RegistrationErrors{Username: []string{MsgUsernameLength}}},
		{name: "email syntax", user: "someone", email: "a@b", pw: okPw,
			want: RegistrationErrors{UserEmail: []string{MsgEmailSyntax}}},
		{name: "email dot in domain label", user: "someone", email: "a@b.c", pw: okPw,
			want: RegistrationErrors{UserEmail: []string{MsgEmailSyntax}}},
		{name: "email taken", user: "someone", email: "a@b.co", pw: okPw, takenEmail: true,
			want: RegistrationErrors{UserEmail: []string{MsgEmailTaken}}},
		{name: "email taken ignored when syntax invalid", user: "someone", email: "nope", pw: okPw, takenEmail: true,
			want: RegistrationErrors{UserEmail: []string{MsgEmailSyntax}}},
		{name: "short and few unique", user: "someone", email: "a@b.co", pw: "aaa",
			want: RegistrationErrors{Password: []string{MsgPasswordLength, MsgPasswordUnique}}},
		{name: "long", user: "someone", email: "a@b.co", pw: strings.Repeat("abcd", 9),
			want: RegistrationErrors{Password: []string{MsgPasswordLength}}},
		{name: "exactly 3 unique", user: "someone", email: "a@b.co", pw: "abcabcabc",
			want: RegistrationErrors{Password: []string{MsgPasswordUnique}}},
		{name: "simple password any case", user: "someone", email: "a@b.co", pw: "PassWord",
			want: RegistrationErrors{Password: []string{MsgPasswordTooSimple}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ValidateRegistration(c.user, c.email, c.pw, c.takenUser, c.takenEmail)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			if got.Empty() != c.want.Empty() {
				t.Fatalf("Empty() = %v", got.Empty())
			}
		})
	}
	if !UsernameNeedsLookup("someone") || UsernameNeedsLookup("a") {
		t.Error("UsernameNeedsLookup")
	}
	if !EmailNeedsLookup("a@b.co") || EmailNeedsLookup("a@b") {
		t.Error("EmailNeedsLookup")
	}
}
