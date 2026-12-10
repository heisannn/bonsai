package webapi

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

func TestFriends(t *testing.T) {
	h := newHarness(t)
	h.db.online = []int32{4}
	alice, bob := h.login("alice"), h.login("bob smith")
	add := func(session string, target int32) response {
		return h.do(http.MethodPost, "/api/v2/friends", `{"target_id":`+strconv.Itoa(int(target))+`}`, "Cookie", session)
	}

	h.mustStatus(h.do(http.MethodGet, "/api/v2/friends", ""), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/friends", `{"target_id":4}`), http.StatusUnauthorized)
	h.mustStatus(add(alice, h.alice.ID), http.StatusBadRequest)
	h.mustStatus(add(alice, 0), http.StatusBadRequest)
	h.mustStatus(add(alice, h.hidden.ID), http.StatusNotFound)
	h.mustStatus(add(alice, 999), http.StatusNotFound)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/friends", `{"target_id":4}`, "Cookie", alice, "Content-Type", "text/plain"),
		http.StatusUnsupportedMediaType)

	r := add(alice, h.bob.ID)
	h.mustStatus(r, http.StatusOK)
	var rel api.UserRelation
	r.decode(&rel)
	if rel.TargetId != h.bob.ID || rel.Target.Username != "Bob Smith" || rel.Mutual || rel.RelationType != api.Friend {
		t.Fatalf("relation = %+v", rel)
	}
	r = add(bob, h.alice.ID)
	h.mustStatus(r, http.StatusOK)
	r.decode(&rel)
	if !rel.Mutual {
		t.Fatalf("bob -> alice should be mutual: %+v", rel)
	}
	h.mustStatus(add(alice, h.bob.ID), http.StatusOK) // already a friend

	// Alice's earlier friend Hidden is restricted, so only Bob is listed.
	r = h.do(http.MethodGet, "/api/v2/friends", "", "Cookie", alice)
	h.mustStatus(r, http.StatusOK)
	var list []api.UserRelation
	r.decode(&list)
	if len(list) != 1 || list[0].TargetId != h.bob.ID || !list[0].Mutual || !list[0].Target.IsOnline {
		t.Fatalf("friends = %+v", list)
	}

	h.mustStatus(h.do(http.MethodDelete, "/api/v2/friends/4", "", "Cookie", alice, "Origin", "https://evil.example"), http.StatusForbidden)
	h.mustStatus(h.do(http.MethodDelete, "/api/v2/friends/4", ""), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodDelete, "/api/v2/friends/4", "", "Cookie", alice), http.StatusNoContent)
	h.mustStatus(h.do(http.MethodDelete, "/api/v2/friends/4", "", "Cookie", alice), http.StatusNoContent)
	r = h.do(http.MethodGet, "/api/v2/friends", "", "Cookie", alice)
	h.mustStatus(r, http.StatusOK)
	if strings.TrimSpace(r.Body.String()) != "[]" {
		t.Fatalf("friends after remove = %s", r.Body)
	}
}

func TestFavourites(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.login("alice"), h.login("bob smith")
	toggle := func(session, set, action string) response {
		return h.do(http.MethodPost, "/api/v2/beatmapsets/"+set+"/favourites", `{"action":"`+action+`"}`, "Cookie", session)
	}

	h.mustStatus(h.do(http.MethodPost, "/api/v2/beatmapsets/39804/favourites", `{"action":"favourite"}`), http.StatusUnauthorized)
	h.mustStatus(toggle(alice, "39804", "love"), http.StatusBadRequest)
	h.mustStatus(toggle(alice, "424242", "favourite"), http.StatusNotFound)

	r := toggle(alice, "39804", "favourite")
	h.mustStatus(r, http.StatusOK)
	var st api.FavouriteStatus
	r.decode(&st)
	if st != (api.FavouriteStatus{FavouriteCount: 8, HasFavourited: true}) {
		t.Fatalf("status = %+v", st)
	}
	toggle(alice, "39804", "favourite") // idempotent
	h.mustStatus(toggle(alice, "1", "favourite"), http.StatusOK)

	var set api.BeatmapsetExtended
	h.do(http.MethodGet, "/api/v2/beatmapsets/39804", "", "Cookie", alice).decode(&set)
	if set.FavouriteCount != 8 || set.HasFavourited == nil || !*set.HasFavourited {
		t.Fatalf("alice's view = %+v", set)
	}
	set = api.BeatmapsetExtended{}
	h.do(http.MethodGet, "/api/v2/beatmapsets/39804", "", "Cookie", bob).decode(&set)
	if set.HasFavourited == nil || *set.HasFavourited {
		t.Fatalf("bob's view = %+v", set)
	}
	set = api.BeatmapsetExtended{}
	h.do(http.MethodGet, "/api/v2/beatmapsets/39804", "").decode(&set)
	if set.HasFavourited != nil {
		t.Fatalf("anonymous view = %+v", set)
	}

	var res api.SearchResult
	h.do(http.MethodGet, "/api/v2/search?mode=beatmapset&query=dive", "", "Cookie", alice).decode(&res)
	if res.Beatmapset == nil || len(res.Beatmapset.Data) != 1 || res.Beatmapset.Data[0].HasFavourited == nil ||
		!*res.Beatmapset.Data[0].HasFavourited {
		t.Fatalf("search = %+v", res.Beatmapset)
	}

	r = h.do(http.MethodGet, "/api/v2/users/3/beatmapsets/favourite", "", "Cookie", bob)
	h.mustStatus(r, http.StatusOK)
	var favs []api.BeatmapsetExtended
	r.decode(&favs)
	if len(favs) != 2 || favs[0].Id != 1 || favs[1].Id != 39804 || favs[0].HasFavourited == nil || *favs[0].HasFavourited {
		t.Fatalf("alice's favourites as bob = %+v", favs)
	}
	favs = nil
	h.do(http.MethodGet, "/api/v2/users/@alice/beatmapsets/favourite?limit=1&offset=1", "").decode(&favs)
	if len(favs) != 1 || favs[0].Id != 39804 || favs[0].HasFavourited != nil {
		t.Fatalf("paged favourites = %+v", favs)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/users/5/beatmapsets/favourite", ""), http.StatusNotFound)
	r = h.do(http.MethodGet, "/api/v2/users/4/beatmapsets/favourite", "")
	h.mustStatus(r, http.StatusOK)
	if strings.TrimSpace(r.Body.String()) != "[]" {
		t.Fatalf("bob's favourites = %s", r.Body)
	}

	r = toggle(alice, "39804", "unfavourite")
	h.mustStatus(r, http.StatusOK)
	r.decode(&st)
	if st != (api.FavouriteStatus{FavouriteCount: 7, HasFavourited: false}) {
		t.Fatalf("after unfavourite = %+v", st)
	}
}

func TestComments(t *testing.T) {
	h := newHarness(t)
	staff := h.db.addUser(sqlc.User{Name: "Mod", PwBcrypt: h.alice.PwBcrypt,
		Privileges: int32(auth.PrivUnrestricted | auth.PrivVerified | auth.PrivModerator), Country: "JP"})
	silenceEnd := time.Now().Add(time.Hour)
	silenced := h.db.addUser(sqlc.User{Name: "Quiet", PwBcrypt: h.alice.PwBcrypt,
		Privileges: int32(auth.PrivUnrestricted | auth.PrivVerified), Country: "JP", SilenceEnd: &silenceEnd})
	h.db.online = []int32{3}
	alice, bob := h.login("alice"), h.login("bob smith")
	post := func(session, kind string, id, msg string) response {
		return h.do(http.MethodPost, "/api/v2/comments",
			`{"commentable_type":"`+kind+`","commentable_id":`+id+`,"message":"`+msg+`"}`, "Cookie", session)
	}

	h.mustStatus(h.do(http.MethodPost, "/api/v2/comments", `{}`), http.StatusUnauthorized)
	h.mustStatus(post(h.sessionFor(h.hidden), "beatmapset", "39804", "hi"), http.StatusForbidden)
	h.mustStatus(post(h.sessionFor(silenced), "beatmapset", "39804", "hi"), http.StatusForbidden)
	h.mustStatus(post(alice, "forum", "39804", "hi"), http.StatusBadRequest)
	h.mustStatus(post(alice, "beatmapset", "0", "hi"), http.StatusBadRequest)
	h.mustStatus(post(alice, "beatmapset", "39804", "   "), http.StatusBadRequest)
	h.mustStatus(post(alice, "beatmapset", "39804", strings.Repeat("あ", maxCommentRunes+1)), http.StatusBadRequest)
	h.mustStatus(post(alice, "beatmapset", "424242", "hi"), http.StatusNotFound)
	h.mustStatus(post(alice, "beatmap", "4294967296", "hi"), http.StatusNotFound)
	h.mustStatus(post(alice, "score", "999", "hi"), http.StatusNotFound)

	r := post(alice, "beatmapset", "39804", "  first!  ")
	h.mustStatus(r, http.StatusCreated)
	var created api.CommentBundle
	r.decode(&created)
	if len(created.Comments) != 1 || created.Comments[0].Message != "first!" || created.Comments[0].UserId != h.alice.ID ||
		created.Comments[0].CommentableType != api.CommentableTypeBeatmapset || created.Comments[0].CommentableId != 39804 ||
		len(created.Users) != 1 || !created.Users[0].IsOnline || created.Total != 1 || created.HasMore {
		t.Fatalf("created = %+v", created)
	}
	h.mustStatus(post(bob, "beatmapset", "39804", strings.Repeat("あ", maxCommentRunes)), http.StatusCreated)
	h.mustStatus(post(alice, "beatmapset", "39804", "third"), http.StatusCreated)
	h.mustStatus(post(alice, "beatmap", "129891", "on the map"), http.StatusCreated)
	h.mustStatus(post(alice, "score", "100", "nice score"), http.StatusCreated)
	h.db.comments = append(h.db.comments, sqlc.Comment{ID: 99, TargetID: 39804, TargetType: "song", UserID: h.hidden.ID,
		Comment: "old", CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})

	list := func(query string, header ...string) api.CommentBundle {
		t.Helper()
		r := h.do(http.MethodGet, "/api/v2/comments?"+query, "", header...)
		h.mustStatus(r, http.StatusOK)
		var b api.CommentBundle
		r.decode(&b)
		return b
	}
	b := list("commentable_type=beatmapset&commentable_id=39804&limit=2")
	if b.Total != 3 || !b.HasMore || len(b.Comments) != 2 || b.Comments[0].Message != "third" ||
		b.Comments[1].UserId != h.bob.ID || len(b.Users) != 2 || b.Users[0].Id != h.alice.ID || !b.Users[0].IsOnline ||
		b.Users[1].IsOnline {
		t.Fatalf("page 1 = %+v", b)
	}
	b = list("commentable_type=beatmapset&commentable_id=39804&limit=2&offset=2")
	if b.Total != 3 || b.HasMore || len(b.Comments) != 1 || b.Comments[0].Message != "first!" || len(b.Users) != 1 {
		t.Fatalf("page 2 = %+v", b)
	}
	if b = list("commentable_type=beatmapset&commentable_id=39804", "Cookie", h.sessionFor(staff)); b.Total != 4 {
		t.Fatalf("staff total = %d", b.Total)
	}
	if b = list("commentable_type=beatmapset&commentable_id=39804", "Cookie", h.sessionFor(h.hidden)); b.Total != 4 {
		t.Fatalf("author total = %d", b.Total)
	}
	if b = list("commentable_type=score&commentable_id=100"); b.Total != 1 || b.Comments[0].Message != "nice score" ||
		b.Comments[0].CommentableType != api.CommentableTypeScore {
		t.Fatalf("score comments = %+v", b)
	}
	if b = list("commentable_type=beatmap&commentable_id=1"); b.Total != 0 || b.Comments == nil || b.Users == nil {
		t.Fatalf("empty = %+v", b)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/comments?commentable_type=forum&commentable_id=1", ""), http.StatusBadRequest)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/comments?commentable_type=beatmap&commentable_id=0", ""), http.StatusBadRequest)
}
