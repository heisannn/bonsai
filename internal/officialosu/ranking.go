package officialosu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	// rankingPageSize and rankingLastPage are fixed by the API: the
	// performance ranking lists the top 10,000 in 200 pages of 50.
	rankingPageSize = 50
	rankingLastPage = 200

	rankingTTL         = 15 * time.Minute
	rankingCachePrefix = "bonsai:official_rankings:"
	cacheTimeout       = 500 * time.Millisecond

	// fallbackRankExponent is k in rank ∝ pp^-k past the top 10,000 when the
	// player's own Bancho rank gives no second anchor. It roughly matches the
	// osu! standard pp distribution between ranks 10k and 100k.
	fallbackRankExponent = 3.0
)

// GetPerformanceRankingPage returns page (1-200) of mode's pp ranking,
// cached for rankingTTL when a cache is configured.
func (c *Client) GetPerformanceRankingPage(ctx context.Context, mode string, page int) (RankingPage, error) {
	if !c.Configured() {
		return RankingPage{}, ErrNotConfigured
	}
	path := fmt.Sprintf("/rankings/%s/performance?cursor%%5Bpage%%5D=%d", mode, page)
	key := rankingCachePrefix + path
	if c.cache != nil {
		cctx, cancel := context.WithTimeout(ctx, cacheTimeout)
		raw, ok, err := c.cache.Get(cctx, key)
		cancel()
		var p RankingPage
		switch {
		case err != nil:
			c.logger.Warn("ranking cache get failed", "key", key, "err", err)
		case ok && json.Unmarshal(raw, &p) == nil:
			return p, nil
		}
	}
	raw, err := c.Get(ctx, path)
	if err != nil {
		return RankingPage{}, err
	}
	var p RankingPage
	if err := json.Unmarshal(raw, &p); err != nil {
		return RankingPage{}, err
	}
	if c.cache != nil {
		cctx, cancel := context.WithTimeout(ctx, cacheTimeout)
		defer cancel()
		if err := c.cache.Set(cctx, key, raw, rankingTTL); err != nil {
			c.logger.Warn("ranking cache set failed", "key", key, "err", err)
		}
	}
	return p, nil
}

func entryRank(page, idx int, e RankingEntry) int32 {
	if e.GlobalRank > 0 {
		return e.GlobalRank
	}
	return int32((page-1)*rankingPageSize + idx + 1)
}

// RankForPP estimates the Bancho global rank a player with targetPP would
// hold in mode. basePP and baseRank are the player's own synced Bancho pp
// and rank: an unchanged pp returns baseRank without any request, and past
// the top 10,000 they anchor the interpolation.
func (c *Client) RankForPP(ctx context.Context, mode string, targetPP, basePP float64, baseRank int32) (int32, error) {
	if targetPP <= 0 {
		return 0, nil
	}
	if baseRank > 0 && math.Abs(targetPP-basePP) < 1e-6 {
		return baseRank, nil
	}

	pages := map[int]RankingPage{}
	fetch := func(n int) (RankingPage, error) {
		if p, ok := pages[n]; ok {
			return p, nil
		}
		p, err := c.GetPerformanceRankingPage(ctx, mode, n)
		if err != nil {
			return RankingPage{}, err
		}
		if len(p.Ranking) == 0 {
			return RankingPage{}, fmt.Errorf("officialosu: %s ranking page %d is empty", mode, n)
		}
		pages[n] = p
		return p, nil
	}

	last, err := fetch(rankingLastPage)
	if err != nil {
		return 0, err
	}
	lastIdx := len(last.Ranking) - 1
	lastPP := last.Ranking[lastIdx].PP
	lastRank := entryRank(rankingLastPage, lastIdx, last.Ranking[lastIdx])

	if targetPP < lastPP {
		return interpolateRank(targetPP, lastPP, lastRank, basePP, baseRank), nil
	}

	// Pages are sorted by pp descending: find the first page whose last
	// entry the target reaches, then the first entry on it.
	lo, hi := 1, rankingLastPage
	for lo < hi {
		mid := (lo + hi) / 2
		p, err := fetch(mid)
		if err != nil {
			return 0, err
		}
		if p.Ranking[len(p.Ranking)-1].PP <= targetPP {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	p, err := fetch(lo)
	if err != nil {
		return 0, err
	}
	for i, e := range p.Ranking {
		if e.PP <= targetPP {
			return entryRank(lo, i, e), nil
		}
	}
	return 0, errors.New("officialosu: ranking pages are not sorted by pp")
}

func interpolateRank(targetPP, lastPP float64, lastRank int32, basePP float64, baseRank int32) int32 {
	k := fallbackRankExponent
	if baseRank > lastRank && basePP > 0 && basePP < lastPP {
		k = math.Log(float64(baseRank)/float64(lastRank)) / math.Log(lastPP/basePP)
	}
	r := float64(lastRank) * math.Pow(lastPP/targetPP, k)
	return int32(min(max(math.Round(r), float64(lastRank)+1), math.MaxInt32))
}
