package search

import (
	"sort"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
)

// container merges duplicate results and computes the ranking score.
//
// The scoring starts from SearXNG's calculate_score():
//
//	weight = product(engine.weight * engine authority for every engine)
//	weight *= 1 + log2(len(positions))
//	score   = sum(weight / position for every position)
//
// so a result that several engines agree on outranks a single-engine hit, and a
// result ranked first by its engine outranks one ranked tenth. The merge score is
// then multiplied by the relevance pass in relevance.go, which knows the query.
type container struct {
	index map[string]*models.Result
	keys  []string
}

func newContainer() *container {
	return &container{index: map[string]*models.Result{}}
}

// addAll merges every result of one engine, keeping the engine's own ordering
// as the position signal.
func (c *container) addAll(results []models.Result, engineName string, weight float64, category string) {
	for i := range results {
		res := results[i]
		if res.URL == "" {
			continue
		}
		res.Engine = engineName
		res.Category = category
		c.add(res, i+1)
	}
}

// add merges a single result at the given 1-based position.
func (c *container) add(res models.Result, position int) {
	key := DedupKey(res.URL)
	if existing, ok := c.index[key]; ok {
		merge(existing, res, position)
		return
	}
	res.Engines = []string{res.Engine}
	res.Positions = []int{position}
	if res.Category == "" {
		res.Category = models.CategoryGeneral
	}
	res.SetParsedURL()
	stored := res
	c.index[key] = &stored
	c.keys = append(c.keys, key)
}

// merge folds a duplicate into the result already stored.
func merge(dst *models.Result, src models.Result, position int) {
	// Prefer the richer snippet and the longer title, like SearXNG.
	if len(src.Content) > len(dst.Content) {
		dst.Content = src.Content
	}
	if len(src.Title) > len(dst.Title) {
		dst.Title = src.Title
	}
	if dst.ThumbnailSrc == "" {
		dst.ThumbnailSrc = src.ThumbnailSrc
	}
	if dst.ImgSrc == "" {
		dst.ImgSrc = src.ImgSrc
	}
	if dst.PublishedDate == nil {
		dst.PublishedDate = src.PublishedDate
	}
	if !dst.Owns(src.Engine) {
		dst.Engines = append(dst.Engines, src.Engine)
	}
	dst.Positions = append(dst.Positions, position)

	// Prefer an https URL when one of the engines reported it.
	if strings.HasPrefix(dst.URL, "http://") && strings.HasPrefix(src.URL, "https://") {
		dst.URL = src.URL
		dst.SetParsedURL()
	}
}

// close computes scores and returns the results, highest score first. The query
// is needed by the relevance pass; a nil query scores on merge signals only.
func (c *container) close(cfg *config.Config, q *models.SearchQuery) []models.Result {
	weights := engineWeights(cfg)
	now := time.Now()

	out := make([]models.Result, 0, len(c.keys))
	for _, key := range c.keys {
		res := c.index[key]
		merge := score(res, weights)
		relevance, host, freshness := relevanceParts(q, res, now)
		res.Score = merge * relevance * host * freshness
		// The breakdown is always filled: it is the same arithmetic that just
		// decided the order, and the search layer drops it for requests that did
		// not ask for explain=1. Recomputing it later would be a second
		// implementation that could disagree with the ranking.
		res.Breakdown = &models.ScoreBreakdown{
			WeightProduct: engineWeightProduct(res, weights),
			Authority:     authorityProduct(res),
			Agreement:     agreementFactor(len(res.Positions)),
			MergeScore:    merge,
			Relevance:     relevance,
			HostIntent:    host,
			Freshness:     freshness,
			Final:         res.Score,
		}
		out = append(out, *res)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].URL < out[j].URL
		}
		return out[i].Score > out[j].Score
	})
	return out
}

// score implements SearXNG's calculate_score with the authority tiers and the
// damped agreement factor from relevance.go.
func score(res *models.Result, weights map[string]float64) float64 {
	weight := 1.0
	for _, name := range res.Engines {
		w := 1.0
		if configured, ok := weights[name]; ok {
			w = configured
		}
		weight *= w * authority(name)
	}
	weight *= agreementFactor(len(res.Positions))

	total := 0.0
	for _, position := range res.Positions {
		if position < 1 {
			position = 1
		}
		total += weight / float64(position)
	}
	return total
}

// engineWeightProduct is the configured-weight half of the merge weight, kept
// apart from authority so a breakdown can say "this engine is trusted" without
// confusing it with "this engine was configured heavier".
func engineWeightProduct(res *models.Result, weights map[string]float64) float64 {
	product := 1.0
	for _, name := range res.Engines {
		if w, ok := weights[name]; ok {
			product *= w
		}
	}
	return product
}

// authorityProduct is the built-in trust tier half of the merge weight.
func authorityProduct(res *models.Result) float64 {
	product := 1.0
	for _, name := range res.Engines {
		product *= authority(name)
	}
	return product
}

// engineWeights reads the configured weight of every engine.
func engineWeights(cfg *config.Config) map[string]float64 {
	out := make(map[string]float64, len(cfg.Engines))
	for _, ec := range cfg.Engines {
		w := 1.0
		if ec.Weight != nil {
			w = *ec.Weight
		}
		out[ec.Name] = w
	}
	return out
}
