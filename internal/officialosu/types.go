package officialosu

import (
	"encoding/json"
	"fmt"
	"time"
)

// User is the subset of an API v2 user (with statistics for one mode) bonsai uses.
type User struct {
	ID          int32          `json:"id"`
	Username    string         `json:"username"`
	CountryCode string         `json:"country_code"`
	Statistics  UserStatistics `json:"statistics"`
}

// UserStatistics is a user's profile statistics in one mode.
type UserStatistics struct {
	PP           float64 `json:"pp"`
	GlobalRank   int32   `json:"global_rank"`  // 0 when unranked (null)
	HitAccuracy  float64 `json:"hit_accuracy"` // percent, 0..100
	RankedScore  int64   `json:"ranked_score"`
	TotalScore   int64   `json:"total_score"`
	PlayCount    int64   `json:"play_count"`
	PlayTime     int64   `json:"play_time"` // seconds
	MaximumCombo int64   `json:"maximum_combo"`
	TotalHits    int64   `json:"total_hits"`
	GradeCounts  struct {
		SS  int64 `json:"ss"`
		SSH int64 `json:"ssh"`
		S   int64 `json:"s"`
		SH  int64 `json:"sh"`
		A   int64 `json:"a"`
	} `json:"grade_counts"`
}

// Score is a legacy-format API v2 score.
type Score struct {
	ID         int64    `json:"id"`
	UserID     int32    `json:"user_id"`
	Score      int64    `json:"score"`
	PP         float64  `json:"pp"`       // 0 when null
	Accuracy   float64  `json:"accuracy"` // fraction, 0..1 (not percent)
	MaxCombo   int32    `json:"max_combo"`
	Perfect    bool     `json:"perfect"`
	Mods       []string `json:"mods"`
	Rank       string   `json:"rank"` // grade: XH, X, SH, S, A, B, C, D, F
	CreatedAt  Time     `json:"created_at"`
	Statistics struct {
		N50   int32 `json:"count_50"`
		N100  int32 `json:"count_100"`
		N300  int32 `json:"count_300"`
		Nmiss int32 `json:"count_miss"`
		Nkatu int32 `json:"count_katu"`
		Ngeki int32 `json:"count_geki"`
	} `json:"statistics"`
	Beatmap struct {
		ID       int32  `json:"id"`
		Checksum string `json:"checksum"`
	} `json:"beatmap"`
}

// RankingPage is one page (50 users) of a performance ranking.
type RankingPage struct {
	Ranking []RankingEntry `json:"ranking"`
}

// RankingEntry is one user on a ranking page.
type RankingEntry struct {
	PP         float64 `json:"pp"`
	GlobalRank int32   `json:"global_rank"`
	User       struct {
		ID       int32  `json:"id"`
		Username string `json:"username"`
	} `json:"user"`
}

// Time accepts RFC 3339 and zone-less timestamps (UTC); null stays zero.
type Time time.Time

func (t Time) MarshalJSON() ([]byte, error) {
	if time.Time(t).IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(time.Time(t).UTC().Format(time.RFC3339))
}

func (t *Time) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if v == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, v); err == nil {
			*t = Time(parsed.UTC())
			return nil
		}
	}
	return fmt.Errorf("officialosu: unparseable time %q", v)
}
