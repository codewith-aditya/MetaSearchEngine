package search

import (
	"reflect"
	"testing"

	"metasucherengine/internal/models"
)

// infoboxEngineIDs renders a list as "engine|id" strings so that ordering
// assertions read as one line.
func infoboxEngineIDs(list []models.Infobox) []string {
	out := make([]string, 0, len(list))
	for _, ib := range list {
		out = append(out, ib.Engine+"|"+ib.ID)
	}
	return out
}

func TestMergeInfoboxesSameID(t *testing.T) {
	first := models.Infobox{
		Infobox: "wikipedia",
		ID:      "Go (programming language)",
		Content: "short",
		Engine:  "wikipedia",
		Attributes: []models.InfoboxAttr{
			{Label: "Paradigm", Value: "compiled"},
			{Label: "Designed by", Value: "Robert Griesemer, Rob Pike, Ken Thompson"},
		},
		URLs: []models.InfoboxURL{
			{Title: "Go (programming language)", URL: "https://en.wikipedia.org/wiki/Go_(programming_language)"},
		},
		Meta: map[string]string{"wikidata": "Q37227"},
	}
	second := models.Infobox{
		Infobox: "wikipedia",
		ID:      "Go (programming language)",
		Content: "a considerably longer summary of the Go programming language",
		Engine:  "duckduckgo",
		Attributes: []models.InfoboxAttr{
			{Label: "paradigm", Value: "compiled, concurrent, imperative"},
			{Label: "Stable release", Value: "1.27"},
		},
		URLs: []models.InfoboxURL{
			// Same page, trailing slash only: a duplicate.
			{Title: "Go", URL: "https://en.wikipedia.org/wiki/Go_(programming_language)/"},
			{Title: "go.dev", URL: "https://go.dev/"},
		},
		Meta: map[string]string{"wikidata": "IGNORED", "site": "go.dev"},
	}

	merged, engines := mergeInfoboxes([]models.Infobox{first, second})
	if len(merged) != 1 {
		t.Fatalf("expected the two cards with the same ID to merge, got %d: %+v", len(merged), merged)
	}
	got := merged[0]

	if got.Content != second.Content {
		t.Errorf("Content = %q, want the longer one %q", got.Content, second.Content)
	}
	// The first engine keeps the card; SearXNG's weight tie-break has no
	// counterpart here (see the report).
	if got.Engine != "wikipedia" {
		t.Errorf("Engine = %q, want the first engine %q", got.Engine, "wikipedia")
	}
	if got.ID != first.ID || got.Infobox != first.Infobox {
		t.Errorf("identity changed: ID = %q, Infobox = %q", got.ID, got.Infobox)
	}

	// Attributes are unioned by label: "Paradigm" keeps the first spelling and
	// position but takes the longer value, "Stable release" is appended.
	wantAttrs := []models.InfoboxAttr{
		{Label: "Paradigm", Value: "compiled, concurrent, imperative"},
		{Label: "Designed by", Value: "Robert Griesemer, Rob Pike, Ken Thompson"},
		{Label: "Stable release", Value: "1.27"},
	}
	if !reflect.DeepEqual(got.Attributes, wantAttrs) {
		t.Errorf("Attributes = %+v, want %+v", got.Attributes, wantAttrs)
	}

	// URLs are appended once each.
	wantURLs := []models.InfoboxURL{
		{Title: "Go (programming language)", URL: "https://en.wikipedia.org/wiki/Go_(programming_language)"},
		{Title: "go.dev", URL: "https://go.dev/"},
	}
	if !reflect.DeepEqual(got.URLs, wantURLs) {
		t.Errorf("URLs = %+v, want %+v", got.URLs, wantURLs)
	}

	// Meta fills in missing keys, existing ones win.
	wantMeta := map[string]string{"wikidata": "Q37227", "site": "go.dev"}
	if !reflect.DeepEqual(got.Meta, wantMeta) {
		t.Errorf("Meta = %+v, want %+v", got.Meta, wantMeta)
	}

	wantEngines := map[string][]string{InfoboxKey(got): {"wikipedia", "duckduckgo"}}
	if !reflect.DeepEqual(engines, wantEngines) {
		t.Errorf("engines = %+v, want %+v", engines, wantEngines)
	}
	if InfoboxKey(got) != "Go (programming language)" {
		t.Errorf("InfoboxKey = %q, want the infobox ID", InfoboxKey(got))
	}
}

func TestMergeInfoboxesDifferentIDsDoNotMerge(t *testing.T) {
	goCard := models.Infobox{
		Infobox: "wikipedia",
		ID:      "Go (programming language)",
		Content: "Go is a statically typed language.",
		Engine:  "wikipedia",
		Attributes: []models.InfoboxAttr{
			{Label: "Paradigm", Value: "compiled"},
		},
		URLs: []models.InfoboxURL{
			{Title: "Go (programming language)", URL: "https://en.wikipedia.org/wiki/Go_(programming_language)"},
		},
	}
	rustCard := models.Infobox{
		Infobox: "wikipedia",
		ID:      "Rust (programming language)",
		Content: "Rust is a multi-paradigm language.",
		Engine:  "brave",
		Attributes: []models.InfoboxAttr{
			{Label: "Paradigm", Value: "concurrent"},
		},
		URLs: []models.InfoboxURL{
			{Title: "Rust (programming language)", URL: "https://en.wikipedia.org/wiki/Rust_(programming_language)"},
		},
	}

	// Same publisher name ("wikipedia"), different article: two cards. Merging
	// them would union the attributes of two unrelated languages.
	merged, engines := mergeInfoboxes([]models.Infobox{goCard, rustCard})
	if len(merged) != 2 {
		t.Fatalf("different IDs must not merge, got %d cards: %+v", len(merged), merged)
	}
	if !reflect.DeepEqual(infoboxEngineIDs(merged), []string{
		"wikipedia|Go (programming language)",
		"brave|Rust (programming language)",
	}) {
		t.Errorf("order of the merged cards = %v, want first-seen order", infoboxEngineIDs(merged))
	}
	for i, want := range []models.Infobox{goCard, rustCard} {
		if !reflect.DeepEqual(merged[i].Attributes, want.Attributes) {
			t.Errorf("card %d attributes = %+v, want %+v untouched", i, merged[i].Attributes, want.Attributes)
		}
		if !reflect.DeepEqual(merged[i].URLs, want.URLs) {
			t.Errorf("card %d urls = %+v, want %+v untouched", i, merged[i].URLs, want.URLs)
		}
	}

	wantEngines := map[string][]string{
		"Go (programming language)":   {"wikipedia"},
		"Rust (programming language)": {"brave"},
	}
	if !reflect.DeepEqual(engines, wantEngines) {
		t.Errorf("engines = %+v, want %+v", engines, wantEngines)
	}
}

func TestMergeInfoboxesCaseInsensitiveNameMatch(t *testing.T) {
	// Two engines that ship no ID at all, only the card name.
	first := models.Infobox{
		Infobox: "Wikipedia",
		Content: "short",
		Engine:  "wikipedia",
		URLs: []models.InfoboxURL{
			{Title: "Go", URL: "https://en.wikipedia.org/wiki/Go"},
		},
	}
	second := models.Infobox{
		Infobox: "  wikipedia ",
		Content: "a much longer summary of the same subject",
		Engine:  "duckduckgo",
		URLs: []models.InfoboxURL{
			{Title: "Go (language)", URL: "https://en.wikipedia.org/wiki/Go"},
		},
	}
	other := models.Infobox{
		Infobox: "WIKIDATA",
		Content: "a different source entirely",
		Engine:  "wikidata",
	}

	merged, engines := mergeInfoboxes([]models.Infobox{first, second, other})
	if len(merged) != 2 {
		t.Fatalf("expected WIKIPEDIA/wikipedia to merge and WIKIDATA to stay apart, got %d: %+v", len(merged), merged)
	}
	if merged[0].Infobox != "Wikipedia" {
		t.Errorf("Infobox = %q, want the first spelling", merged[0].Infobox)
	}
	if merged[0].Content != second.Content {
		t.Errorf("Content = %q, want the longer one", merged[0].Content)
	}
	if merged[1].Infobox != "WIKIDATA" {
		t.Errorf("second card = %q, want WIKIDATA untouched", merged[1].Infobox)
	}
	if !reflect.DeepEqual(engines["wikipedia"], []string{"wikipedia", "duckduckgo"}) {
		t.Errorf("engines[wikipedia] = %v, want both engines", engines["wikipedia"])
	}
	if !reflect.DeepEqual(engines["wikidata"], []string{"wikidata"}) {
		t.Errorf("engines[wikidata] = %v, want [wikidata]", engines["wikidata"])
	}
}

func TestMergeInfoboxesNameFromMeta(t *testing.T) {
	// Some engines carry the card name in Meta instead of the Infobox field.
	first := models.Infobox{
		Meta:    map[string]string{"title": "Albert Einstein"},
		Content: "short",
		Engine:  "wikipedia",
	}
	second := models.Infobox{
		Infobox: "albert einstein",
		Content: "a much longer biography of the same person",
		Engine:  "wikidata",
	}

	merged, engines := mergeInfoboxes([]models.Infobox{first, second})
	if len(merged) != 1 {
		t.Fatalf("expected the meta title to match the Infobox name, got %d: %+v", len(merged), merged)
	}
	if merged[0].Infobox != "albert einstein" {
		t.Errorf("Infobox = %q, want the adopted name", merged[0].Infobox)
	}
	if InfoboxKey(merged[0]) != "albert einstein" {
		t.Errorf("InfoboxKey = %q, want the lower-cased name", InfoboxKey(merged[0]))
	}
	if !reflect.DeepEqual(engines["albert einstein"], []string{"wikipedia", "wikidata"}) {
		t.Errorf("engines = %+v, want both engines under the name key", engines)
	}
}

func TestMergeInfoboxesEngineMap(t *testing.T) {
	list := []models.Infobox{
		{Infobox: "wikipedia", ID: "Go", Engine: "wikipedia", Content: "a"},
		// The same engine twice must be recorded once.
		{Infobox: "wikipedia", ID: "Go", Engine: "wikipedia", Content: "b"},
		{Infobox: "wikipedia", ID: "Go", Engine: "duckduckgo", Content: "c"},
		// No ID: the name is the key, and both cards merge.
		{Infobox: "Wikidata", Engine: "wikidata"},
		{Infobox: "wikidata", Engine: "brave"},
		// Neither an engine nor a merge partner.
		{Infobox: "no-engine", ID: "Plain", Content: "d"},
	}

	merged, engines := mergeInfoboxes(list)
	if len(merged) != 3 {
		t.Fatalf("expected 3 merged cards, got %d: %+v", len(merged), merged)
	}
	wantEngines := map[string][]string{
		"Go":       {"wikipedia", "duckduckgo"},
		"wikidata": {"wikidata", "brave"},
		"Plain":    {},
	}
	if !reflect.DeepEqual(engines, wantEngines) {
		t.Fatalf("engines = %+v, want %+v", engines, wantEngines)
	}
	// Every returned card is addressable through InfoboxKey.
	for _, ib := range merged {
		if _, ok := engines[InfoboxKey(ib)]; !ok {
			t.Errorf("InfoboxKey(%+v) = %q is missing from the engine map", ib, InfoboxKey(ib))
		}
	}
	if merged[0].Engine != "wikipedia" {
		t.Errorf("Engine = %q, want the first engine", merged[0].Engine)
	}
}

func TestMergeInfoboxesAdoptsMissingIdentity(t *testing.T) {
	// The first card knows neither ID nor engine, the duplicate knows both.
	first := models.Infobox{Infobox: "wikipedia", Content: "one"}
	second := models.Infobox{
		Infobox: "Wikipedia",
		ID:      "Go (programming language)",
		Engine:  "wikipedia",
		Content: "two",
	}

	merged, engines := mergeInfoboxes([]models.Infobox{first, second})
	if len(merged) != 1 {
		t.Fatalf("expected the unnamed card to merge, got %d: %+v", len(merged), merged)
	}
	if merged[0].ID != "Go (programming language)" {
		t.Errorf("ID = %q, want the ID the duplicate supplied", merged[0].ID)
	}
	if merged[0].Engine != "wikipedia" {
		t.Errorf("Engine = %q, want the engine the duplicate supplied", merged[0].Engine)
	}
	if !reflect.DeepEqual(engines["Go (programming language)"], []string{"wikipedia"}) {
		t.Errorf("engines = %+v, want the engine filed under the adopted ID", engines)
	}
}

func TestMergeInfoboxesEmptyInput(t *testing.T) {
	merged, engines := mergeInfoboxes(nil)
	if merged == nil || len(merged) != 0 {
		t.Errorf("merged = %#v, want an empty non-nil slice (JSON [])", merged)
	}
	if engines == nil || len(engines) != 0 {
		t.Errorf("engines = %#v, want an empty non-nil map", engines)
	}
}

func TestMergeInfoboxesDoesNotMutateInput(t *testing.T) {
	input := []models.Infobox{
		{
			Infobox: "wikipedia",
			ID:      "Go",
			Content: "short",
			Engine:  "wikipedia",
			Attributes: []models.InfoboxAttr{
				{Label: "Paradigm", Value: "compiled"},
			},
			URLs: []models.InfoboxURL{
				{Title: "Go", URL: "https://en.wikipedia.org/wiki/Go"},
			},
			Meta: map[string]string{"wikidata": "Q37227"},
		},
		{
			Infobox: "wikipedia",
			ID:      "Go",
			Content: "a much longer summary",
			Engine:  "duckduckgo",
			Attributes: []models.InfoboxAttr{
				{Label: "Paradigm", Value: "compiled, concurrent"},
				{Label: "Stable release", Value: "1.27"},
			},
			URLs: []models.InfoboxURL{
				{Title: "go.dev", URL: "https://go.dev/"},
			},
			Meta: map[string]string{"site": "go.dev"},
		},
	}
	snapshot := make([]models.Infobox, len(input))
	copy(snapshot, input)
	// The shallow copy aliases the slices and maps: snapshot the contents too.
	for i := range snapshot {
		snapshot[i].Attributes = append([]models.InfoboxAttr(nil), input[i].Attributes...)
		snapshot[i].URLs = append([]models.InfoboxURL(nil), input[i].URLs...)
		meta := make(map[string]string, len(input[i].Meta))
		for k, v := range input[i].Meta {
			meta[k] = v
		}
		snapshot[i].Meta = meta
	}

	merged, _ := mergeInfoboxes(input)
	// Write through the merged card to prove it does not share memory.
	if len(merged) != 1 {
		t.Fatalf("expected 1 merged card, got %d", len(merged))
	}
	merged[0].Attributes[0].Value = "mutated"
	merged[0].URLs[0].Title = "mutated"
	merged[0].Meta["wikidata"] = "mutated"

	if !reflect.DeepEqual(input, snapshot) {
		t.Errorf("input mutated by merging:\n got %+v\nwant %+v", input, snapshot)
	}
}

func TestDisplayTypeFor(t *testing.T) {
	tests := []struct {
		name     string
		category string
		res      models.Result
		want     string
	}{
		{
			name:     "images category with ImgSrc",
			category: models.CategoryImages,
			res:      models.Result{URL: "https://img.test/a.jpg", ImgSrc: "https://img.test/a.jpg"},
			want:     DisplayTypeImage,
		},
		{
			name:     "images category without ImgSrc",
			category: models.CategoryImages,
			res:      models.Result{URL: "https://img.test/page"},
			want:     DisplayTypeDefault,
		},
		{
			name:     "videos category with a length",
			category: models.CategoryVideos,
			res:      models.Result{URL: "https://video.test/v", Metadata: map[string]string{"length": "2:05"}},
			want:     DisplayTypeVideo,
		},
		{
			name:     "videos category with a duration",
			category: models.CategoryVideos,
			res:      models.Result{URL: "https://video.test/v", Metadata: map[string]string{"duration": "PT2M5S"}},
			want:     DisplayTypeVideo,
		},
		{
			name:     "videos category with an embedded player",
			category: models.CategoryVideos,
			res:      models.Result{URL: "https://video.test/v", IFrameSrc: "https://video.test/embed/v"},
			want:     DisplayTypeVideo,
		},
		{
			name:     "videos category with nothing to play",
			category: models.CategoryVideos,
			res:      models.Result{URL: "https://video.test/v"},
			want:     DisplayTypeDefault,
		},
		{
			name:     "videos category with an empty length",
			category: models.CategoryVideos,
			res:      models.Result{URL: "https://video.test/v", Metadata: map[string]string{"length": "  "}},
			want:     DisplayTypeDefault,
		},
		{
			name:     "map category",
			category: models.CategoryMap,
			res:      models.Result{URL: "https://map.test/berlin"},
			want:     DisplayTypeMap,
		},
		{
			// The wikipedia engine puts the article thumbnail into ImgSrc on
			// general results; that is not an image card.
			name:     "general category with a thumbnail",
			category: models.CategoryGeneral,
			res:      models.Result{URL: "https://en.wikipedia.org/wiki/Go", ImgSrc: "https://upload.wikimedia.org/go.png"},
			want:     DisplayTypeDefault,
		},
		{
			name:     "general category",
			category: models.CategoryGeneral,
			res:      models.Result{URL: "https://example.test/a", Content: "a snippet"},
			want:     DisplayTypeDefault,
		},
		{
			// Music engines fill in "length" as well; that is not a video.
			name:     "music category with a length",
			category: models.CategoryMusic,
			res:      models.Result{URL: "https://music.test/track", Metadata: map[string]string{"length": "3:33"}},
			want:     DisplayTypeDefault,
		},
		{
			name:     "scientific publications",
			category: models.CategoryScientificPublications,
			res:      models.Result{URL: "https://doi.test/10.1/x", Metadata: map[string]string{"doi": "10.1/x"}},
			want:     DisplayTypeDefault,
		},
		{
			name:     "empty category falls back to the result category",
			category: "",
			res:      models.Result{URL: "https://img.test/a.jpg", ImgSrc: "https://img.test/a.jpg", Category: models.CategoryImages},
			want:     DisplayTypeImage,
		},
		{
			name:     "an explicit result template wins",
			category: models.CategoryGeneral,
			res:      models.Result{URL: "https://example.test/a", Template: "images.html"},
			want:     DisplayTypeImage,
		},
		{
			name:     "video template",
			category: models.CategoryGeneral,
			res:      models.Result{URL: "https://example.test/a", Template: "videos.html"},
			want:     DisplayTypeVideo,
		},
		{
			name:     "map template",
			category: models.CategoryGeneral,
			res:      models.Result{URL: "https://example.test/a", Template: "map.html"},
			want:     DisplayTypeMap,
		},
		{
			name:     "a default template does not override the category",
			category: models.CategoryMap,
			res:      models.Result{URL: "https://example.test/a", Template: "default.html"},
			want:     DisplayTypeMap,
		},
		{
			// Templates with no display type of their own (paper.html,
			// code.html, ...) fall back to the category.
			name:     "an unrelated template falls through",
			category: models.CategoryVideos,
			res:      models.Result{URL: "https://example.test/a", Template: "paper.html"},
			want:     DisplayTypeDefault,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DisplayTypeFor(tt.category, tt.res); got != tt.want {
				t.Fatalf("DisplayTypeFor(%q, %+v) = %q, want %q", tt.category, tt.res, got, tt.want)
			}
		})
	}
}

func TestOrderInfoboxes(t *testing.T) {
	input := []models.Infobox{
		{Infobox: "wikidata", ID: "Q2", Engine: "beta"},
		{Infobox: "wikipedia", ID: "Zeta", Engine: "alpha"},
		{Infobox: "wikipedia", ID: "Alpha", Engine: "alpha"},
	}
	snapshot := append([]models.Infobox(nil), input...)

	got := orderInfoboxes(input)
	want := []string{"alpha|Alpha", "alpha|Zeta", "beta|Q2"}
	if !reflect.DeepEqual(infoboxEngineIDs(got), want) {
		t.Fatalf("order = %v, want %v (engine, then ID)", infoboxEngineIDs(got), want)
	}
	if !reflect.DeepEqual(input, snapshot) {
		t.Errorf("orderInfoboxes mutated its input: %+v", input)
	}

	// The same set in another input order sorts identically, and sorting twice
	// changes nothing: the order is a property of the cards, not of the arrival
	// order the engines happened to answer in.
	reversed := []models.Infobox{input[2], input[1], input[0]}
	if other := orderInfoboxes(reversed); !reflect.DeepEqual(infoboxEngineIDs(other), want) {
		t.Errorf("reversed input order = %v, want %v", infoboxEngineIDs(other), want)
	}
	if again := orderInfoboxes(got); !reflect.DeepEqual(again, got) {
		t.Errorf("orderInfoboxes is not idempotent: %v vs %v", infoboxEngineIDs(again), infoboxEngineIDs(got))
	}

	// Ties on engine and ID keep their relative order and fall back to the name.
	tied := []models.Infobox{
		{Infobox: "zeta", ID: "same", Engine: "alpha"},
		{Infobox: "alpha", ID: "same", Engine: "alpha"},
	}
	if got := infoboxEngineIDs(orderInfoboxes(tied)); !reflect.DeepEqual(got, []string{"alpha|same", "alpha|same"}) {
		t.Errorf("tied keys changed the engine/ID order: %v", got)
	}
	if names := orderInfoboxes(tied); names[0].Infobox != "alpha" {
		t.Errorf("tie-break picked %q first, want the name order", names[0].Infobox)
	}

	empty := orderInfoboxes(nil)
	if empty == nil || len(empty) != 0 {
		t.Errorf("orderInfoboxes(nil) = %#v, want an empty non-nil slice", empty)
	}
}
