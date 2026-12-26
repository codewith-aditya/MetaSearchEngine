package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// huggingface searches the Hugging Face model hub through its public API: no
// key, one request, and a bare JSON array instead of an envelope:
//
//	[{"id": "hiieu/Meta-Llama-3-8B-Instruct-function-calling-json-mode",
//	  "likes": 73, "downloads": 112, "pipeline_tag": "text-generation",
//	  "library_name": "transformers", "createdAt": "2024-04-20T14:40:19.000Z",
//	  "private": false, "tags": ["transformers", "safetensors", ...]}]
//
// The model id is the path huggingface.co serves, "private" marks models this
// tokenless call should not surface, and createdAt carries milliseconds, which
// is why the date parser falls back to RFC3339Nano. The endpoint takes a limit
// but no page number, so Paging stays off.
type huggingface struct{ *engine.Base }

const (
	// huggingfaceModelsURL is the model search endpoint.
	huggingfaceModelsURL = "https://huggingface.co/api/models"
	// huggingfaceModelURL renders a model card; the API returns no link.
	huggingfaceModelURL = "https://huggingface.co/"
	// huggingfaceLimit is the page size. 20 is the hub's default, asked for
	// explicitly so the page size cannot drift.
	huggingfaceLimit = 20
)

func init() {
	engine.Register("huggingface", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &huggingface{Base: engine.NewBase(cfg, engine.Info{
			Name:       "huggingface",
			Key:        "huggingface",
			Shortcut:   "hf",
			Categories: engine.JoinCategories("it"),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
		})}, nil
	})
}

// huggingfaceModel is one hub entry. The payload also carries _id,
// library_name, trendingScore and (sometimes) gated, config and cardData.
type huggingfaceModel struct {
	ID          string   `json:"id"`
	Likes       int      `json:"likes"`
	Downloads   int      `json:"downloads"`
	PipelineTag string   `json:"pipeline_tag"`
	LibraryName string   `json:"library_name"`
	CreatedAt   string   `json:"createdAt"`
	Private     bool     `json:"private"`
	Tags        []string `json:"tags"`
}

func (h *huggingface) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := h.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("search", q.Query)
	args.Set("limit", strconv.Itoa(huggingfaceLimit))

	req := netx.NewRequest(http.MethodGet, huggingfaceModelsURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (h *huggingface) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var entries []huggingfaceModel
	if err := json.Unmarshal(resp.Body, &entries); err != nil {
		return nil, fmt.Errorf("huggingface: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, model := range entries {
		id := engine.CleanSpace(model.ID)
		// A private model is not public; surfacing it would leak a name the
		// anonymous API should not have confirmed.
		if id == "" || model.Private {
			continue
		}

		res := models.Result{
			URL:     huggingfaceModelURL + id,
			Title:   id,
			Content: huggingfaceContent(model),
		}
		if created := huggingfaceDate(model.CreatedAt); created != nil {
			res.PublishedDate = created
		}
		if meta := huggingfaceMeta(model); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(h.Info().Name, res)
	}

	return out, nil
}

// huggingfaceContent renders "text-generation · transformers · 112 downloads ·
// 73 likes".
func huggingfaceContent(model huggingfaceModel) string {
	parts := make([]string, 0, 4)
	if pipeline := engine.CleanSpace(model.PipelineTag); pipeline != "" {
		parts = append(parts, pipeline)
	}
	if library := engine.CleanSpace(model.LibraryName); library != "" {
		parts = append(parts, library)
	}
	if model.Downloads > 0 {
		parts = append(parts, strconv.Itoa(model.Downloads)+" downloads")
	}
	if model.Likes > 0 {
		parts = append(parts, strconv.Itoa(model.Likes)+" likes")
	}
	if len(parts) == 0 {
		return "model on Hugging Face"
	}
	return strings.Join(parts, " · ")
}

// huggingfaceMeta keeps the hub numbers and the task/library pair.
func huggingfaceMeta(model huggingfaceModel) map[string]string {
	meta := map[string]string{}
	if pipeline := engine.CleanSpace(model.PipelineTag); pipeline != "" {
		meta["pipeline"] = pipeline
	}
	if library := engine.CleanSpace(model.LibraryName); library != "" {
		meta["library"] = library
	}
	if model.Downloads > 0 {
		meta["downloads"] = strconv.Itoa(model.Downloads)
	}
	if model.Likes > 0 {
		meta["likes"] = strconv.Itoa(model.Likes)
	}
	if tags := huggingfaceTags(model.Tags, 5); tags != "" {
		meta["tags"] = tags
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// huggingfaceTags joins the first limit tags, skipping the "base_model:" and
// "region:" bookkeeping entries that no reader wants to see.
func huggingfaceTags(tags []string, limit int) string {
	kept := make([]string, 0, limit)
	for _, tag := range tags {
		tag = engine.CleanSpace(tag)
		if tag == "" || strings.Contains(tag, ":") {
			continue
		}
		kept = append(kept, tag)
		if len(kept) == limit {
			break
		}
	}
	return strings.Join(kept, ", ")
}

// huggingfaceDate parses createdAt ("2024-04-20T14:40:19.000Z"). The
// fractional seconds are why engine.ParseDate alone is not enough: its layouts
// stop at whole seconds.
func huggingfaceDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}
