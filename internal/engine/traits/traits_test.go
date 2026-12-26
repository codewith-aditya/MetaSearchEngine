// SPDX-License-Identifier: AGPL-3.0-or-later

package traits

// The two expectation tables below were generated from SearXNG's
// searx/data/engine_traits.json (the same b1870c87 revision data.go comes from)
// and are hard-coded on
// purpose: data.go is a copy of somebody else's vocabulary, so a test that
// re-derived its expectation from the copy would only prove the copy equals
// itself.  Here a dropped row, a mistyped value or a re-cased key in data.go
// fails a test.

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// lookupCase is one expectation for [Language] or [Region].  An empty want
// means "the engine has no value for this locale", which is as much a part of
// the contract as a hit: it is what lets a caller apply its own default.
type lookupCase struct {
	engine string
	locale string
	want   string
}

// languageCases is the exhaustive expectation table for [Language]: every
// locale of the porting plan against every ported engine.
var languageCases = []lookupCase{
	// google
	{"google", "en", "lang_en"},
	{"google", "en-US", "lang_en"},
	{"google", "en-GB", "lang_en"},
	{"google", "de", "lang_de"},
	{"google", "de-DE", "lang_de"},
	{"google", "de-AT", "lang_de"},
	{"google", "fr", "lang_fr"},
	{"google", "fr-FR", "lang_fr"},
	{"google", "es", "lang_es"},
	{"google", "es-ES", "lang_es"},
	{"google", "it", "lang_it"},
	{"google", "pt", "lang_pt-BR"},
	{"google", "pt-BR", "lang_pt-BR"},
	{"google", "nl", "lang_nl"},
	{"google", "pl", "lang_pl"},
	{"google", "ru", "lang_ru"},
	{"google", "tr", "lang_tr"},
	{"google", "uk", "lang_uk"},
	{"google", "zh", "lang_zh-CN"},
	{"google", "zh-CN", "lang_zh-CN"},
	{"google", "zh-TW", "lang_zh-CN"},
	{"google", "ja", "lang_ja"},
	{"google", "ko", "lang_ko"},
	{"google", "ar", "lang_ar"},
	{"google", "hi", "lang_hi"},
	{"google", "sv", "lang_sv"},
	{"google", "no", ""},
	{"google", "da", "lang_da"},
	{"google", "fi", "lang_fi"},
	{"google", "cs", "lang_cs"},
	{"google", "el", "lang_el"},
	{"google", "he", "lang_iw"},
	{"google", "hu", "lang_hu"},
	{"google", "id", "lang_id"},
	{"google", "ro", "lang_ro"},
	{"google", "th", "lang_th"},
	{"google", "vi", "lang_vi"},
	{"google", "fa", "lang_fa"},
	{"google", "bn", "lang_bn"},
	{"google", "nb-NO", "lang_no"},
	{"google", "nn-NO", "lang_nn"},
	// bing
	{"bing", "en", ""},
	{"bing", "en-US", ""},
	{"bing", "en-GB", ""},
	{"bing", "de", ""},
	{"bing", "de-DE", ""},
	{"bing", "de-AT", ""},
	{"bing", "fr", ""},
	{"bing", "fr-FR", ""},
	{"bing", "es", ""},
	{"bing", "es-ES", ""},
	{"bing", "it", ""},
	{"bing", "pt", ""},
	{"bing", "pt-BR", ""},
	{"bing", "nl", ""},
	{"bing", "pl", ""},
	{"bing", "ru", ""},
	{"bing", "tr", ""},
	{"bing", "uk", ""},
	{"bing", "zh", ""},
	{"bing", "zh-CN", ""},
	{"bing", "zh-TW", ""},
	{"bing", "ja", ""},
	{"bing", "ko", ""},
	{"bing", "ar", ""},
	{"bing", "hi", ""},
	{"bing", "sv", ""},
	{"bing", "no", ""},
	{"bing", "da", ""},
	{"bing", "fi", ""},
	{"bing", "cs", ""},
	{"bing", "el", ""},
	{"bing", "he", ""},
	{"bing", "hu", ""},
	{"bing", "id", ""},
	{"bing", "ro", ""},
	{"bing", "th", ""},
	{"bing", "vi", ""},
	{"bing", "fa", ""},
	{"bing", "bn", ""},
	{"bing", "nb-NO", ""},
	{"bing", "nn-NO", ""},
	// duckduckgo
	{"duckduckgo", "en", "en_US"},
	{"duckduckgo", "en-US", "en_US"},
	{"duckduckgo", "en-GB", "en_US"},
	{"duckduckgo", "de", "de_DE"},
	{"duckduckgo", "de-DE", "de_DE"},
	{"duckduckgo", "de-AT", "de_DE"},
	{"duckduckgo", "fr", "fr_FR"},
	{"duckduckgo", "fr-FR", "fr_FR"},
	{"duckduckgo", "es", "es_ES"},
	{"duckduckgo", "es-ES", "es_ES"},
	{"duckduckgo", "it", "it_IT"},
	{"duckduckgo", "pt", "pt_PT"},
	{"duckduckgo", "pt-BR", "pt_PT"},
	{"duckduckgo", "nl", "nl_NL"},
	{"duckduckgo", "pl", "pl_PL"},
	{"duckduckgo", "ru", "ru_RU"},
	{"duckduckgo", "tr", "tr_TR"},
	{"duckduckgo", "uk", "uk_UA"},
	{"duckduckgo", "zh", ""},
	{"duckduckgo", "zh-CN", ""},
	{"duckduckgo", "zh-TW", ""},
	{"duckduckgo", "ja", "ja_JP"},
	{"duckduckgo", "ko", "ko_KR"},
	{"duckduckgo", "ar", "ar_EG"},
	{"duckduckgo", "hi", "hi_IN"},
	{"duckduckgo", "sv", "sv_SE"},
	{"duckduckgo", "no", ""},
	{"duckduckgo", "da", "da_DK"},
	{"duckduckgo", "fi", "fi_FI"},
	{"duckduckgo", "cs", "cs_CZ"},
	{"duckduckgo", "el", "el_GR"},
	{"duckduckgo", "he", "he_IL"},
	{"duckduckgo", "hu", "hu_HU"},
	{"duckduckgo", "id", "id_ID"},
	{"duckduckgo", "ro", "ro_RO"},
	{"duckduckgo", "th", "th_TH"},
	{"duckduckgo", "vi", "vi_VN"},
	{"duckduckgo", "fa", "fa_IR"},
	{"duckduckgo", "bn", "bn_BD"},
	{"duckduckgo", "nb-NO", "nb_NO"},
	{"duckduckgo", "nn-NO", "nn_NO"},
	// brave
	{"brave", "en", ""},
	{"brave", "en-US", ""},
	{"brave", "en-GB", ""},
	{"brave", "de", ""},
	{"brave", "de-DE", ""},
	{"brave", "de-AT", ""},
	{"brave", "fr", ""},
	{"brave", "fr-FR", ""},
	{"brave", "es", ""},
	{"brave", "es-ES", ""},
	{"brave", "it", ""},
	{"brave", "pt", ""},
	{"brave", "pt-BR", ""},
	{"brave", "nl", ""},
	{"brave", "pl", ""},
	{"brave", "ru", ""},
	{"brave", "tr", ""},
	{"brave", "uk", ""},
	{"brave", "zh", ""},
	{"brave", "zh-CN", ""},
	{"brave", "zh-TW", ""},
	{"brave", "ja", ""},
	{"brave", "ko", ""},
	{"brave", "ar", ""},
	{"brave", "hi", ""},
	{"brave", "sv", ""},
	{"brave", "no", ""},
	{"brave", "da", ""},
	{"brave", "fi", ""},
	{"brave", "cs", ""},
	{"brave", "el", ""},
	{"brave", "he", ""},
	{"brave", "hu", ""},
	{"brave", "id", ""},
	{"brave", "ro", ""},
	{"brave", "th", ""},
	{"brave", "vi", ""},
	{"brave", "fa", ""},
	{"brave", "bn", ""},
	{"brave", "nb-NO", ""},
	{"brave", "nn-NO", ""},
	// wikipedia
	{"wikipedia", "en", "en"},
	{"wikipedia", "en-US", "en"},
	{"wikipedia", "en-GB", "en"},
	{"wikipedia", "de", "de"},
	{"wikipedia", "de-DE", "de"},
	{"wikipedia", "de-AT", "de"},
	{"wikipedia", "fr", "fr"},
	{"wikipedia", "fr-FR", "fr"},
	{"wikipedia", "es", "es"},
	{"wikipedia", "es-ES", "es"},
	{"wikipedia", "it", "it"},
	{"wikipedia", "pt", "pt"},
	{"wikipedia", "pt-BR", "pt"},
	{"wikipedia", "nl", "nl"},
	{"wikipedia", "pl", "pl"},
	{"wikipedia", "ru", "ru"},
	{"wikipedia", "tr", "tr"},
	{"wikipedia", "uk", "uk"},
	{"wikipedia", "zh", "zh"},
	{"wikipedia", "zh-CN", "zh"},
	{"wikipedia", "zh-TW", "zh"},
	{"wikipedia", "ja", "ja"},
	{"wikipedia", "ko", "ko"},
	{"wikipedia", "ar", "ar"},
	{"wikipedia", "hi", "hi"},
	{"wikipedia", "sv", ""},
	{"wikipedia", "no", ""},
	{"wikipedia", "da", "da"},
	{"wikipedia", "fi", "fi"},
	{"wikipedia", "cs", "cs"},
	{"wikipedia", "el", "el"},
	{"wikipedia", "he", "he"},
	{"wikipedia", "hu", "hu"},
	{"wikipedia", "id", "id"},
	{"wikipedia", "ro", "ro"},
	{"wikipedia", "th", "th"},
	{"wikipedia", "vi", "vi"},
	{"wikipedia", "fa", "fa"},
	{"wikipedia", "bn", "bn"},
	{"wikipedia", "nb-NO", "no"},
	{"wikipedia", "nn-NO", ""},
	// mojeek
	{"mojeek", "en", "en"},
	{"mojeek", "en-US", "en"},
	{"mojeek", "en-GB", "en"},
	{"mojeek", "de", "de"},
	{"mojeek", "de-DE", "de"},
	{"mojeek", "de-AT", "de"},
	{"mojeek", "fr", "fr"},
	{"mojeek", "fr-FR", "fr"},
	{"mojeek", "es", "es"},
	{"mojeek", "es-ES", "es"},
	{"mojeek", "it", "it"},
	{"mojeek", "pt", "pt"},
	{"mojeek", "pt-BR", "pt"},
	{"mojeek", "nl", "nl"},
	{"mojeek", "pl", "pl"},
	{"mojeek", "ru", ""},
	{"mojeek", "tr", ""},
	{"mojeek", "uk", ""},
	{"mojeek", "zh", ""},
	{"mojeek", "zh-CN", ""},
	{"mojeek", "zh-TW", ""},
	{"mojeek", "ja", ""},
	{"mojeek", "ko", ""},
	{"mojeek", "ar", ""},
	{"mojeek", "hi", ""},
	{"mojeek", "sv", "sv"},
	{"mojeek", "no", "no"},
	{"mojeek", "da", "da"},
	{"mojeek", "fi", "fi"},
	{"mojeek", "cs", ""},
	{"mojeek", "el", ""},
	{"mojeek", "he", ""},
	{"mojeek", "hu", ""},
	{"mojeek", "id", "id"},
	{"mojeek", "ro", ""},
	{"mojeek", "th", ""},
	{"mojeek", "vi", ""},
	{"mojeek", "fa", ""},
	{"mojeek", "bn", ""},
	{"mojeek", "nb-NO", "nb"},
	{"mojeek", "nn-NO", "nn"},
	// qwant
	{"qwant", "en", ""},
	{"qwant", "en-US", ""},
	{"qwant", "en-GB", ""},
	{"qwant", "de", ""},
	{"qwant", "de-DE", ""},
	{"qwant", "de-AT", ""},
	{"qwant", "fr", ""},
	{"qwant", "fr-FR", ""},
	{"qwant", "es", ""},
	{"qwant", "es-ES", ""},
	{"qwant", "it", ""},
	{"qwant", "pt", ""},
	{"qwant", "pt-BR", ""},
	{"qwant", "nl", ""},
	{"qwant", "pl", ""},
	{"qwant", "ru", ""},
	{"qwant", "tr", ""},
	{"qwant", "uk", ""},
	{"qwant", "zh", ""},
	{"qwant", "zh-CN", ""},
	{"qwant", "zh-TW", ""},
	{"qwant", "ja", ""},
	{"qwant", "ko", ""},
	{"qwant", "ar", ""},
	{"qwant", "hi", ""},
	{"qwant", "sv", ""},
	{"qwant", "no", ""},
	{"qwant", "da", ""},
	{"qwant", "fi", ""},
	{"qwant", "cs", ""},
	{"qwant", "el", ""},
	{"qwant", "he", ""},
	{"qwant", "hu", ""},
	{"qwant", "id", ""},
	{"qwant", "ro", ""},
	{"qwant", "th", ""},
	{"qwant", "vi", ""},
	{"qwant", "fa", ""},
	{"qwant", "bn", ""},
	{"qwant", "nb-NO", ""},
	{"qwant", "nn-NO", ""},
	// startpage
	{"startpage", "en", ""},
	{"startpage", "en-US", ""},
	{"startpage", "en-GB", ""},
	{"startpage", "de", ""},
	{"startpage", "de-DE", ""},
	{"startpage", "de-AT", ""},
	{"startpage", "fr", ""},
	{"startpage", "fr-FR", ""},
	{"startpage", "es", ""},
	{"startpage", "es-ES", ""},
	{"startpage", "it", ""},
	{"startpage", "pt", ""},
	{"startpage", "pt-BR", ""},
	{"startpage", "nl", ""},
	{"startpage", "pl", ""},
	{"startpage", "ru", ""},
	{"startpage", "tr", ""},
	{"startpage", "uk", ""},
	{"startpage", "zh", ""},
	{"startpage", "zh-CN", ""},
	{"startpage", "zh-TW", ""},
	{"startpage", "ja", ""},
	{"startpage", "ko", ""},
	{"startpage", "ar", ""},
	{"startpage", "hi", ""},
	{"startpage", "sv", ""},
	{"startpage", "no", ""},
	{"startpage", "da", ""},
	{"startpage", "fi", ""},
	{"startpage", "cs", ""},
	{"startpage", "el", ""},
	{"startpage", "he", ""},
	{"startpage", "hu", ""},
	{"startpage", "id", ""},
	{"startpage", "ro", ""},
	{"startpage", "th", ""},
	{"startpage", "vi", ""},
	{"startpage", "fa", ""},
	{"startpage", "bn", ""},
	{"startpage", "nb-NO", ""},
	{"startpage", "nn-NO", ""},
}

// regionCases does the same for [Region].  Regions are territory keyed
// upstream, so a bare language never matches -- which is why most of these
// rows want the empty string.
var regionCases = []lookupCase{
	// google
	{"google", "en", ""},
	{"google", "en-US", "US"},
	{"google", "en-GB", "GB"},
	{"google", "de", ""},
	{"google", "de-DE", "DE"},
	{"google", "de-AT", "AT"},
	{"google", "fr", ""},
	{"google", "fr-FR", "FR"},
	{"google", "es", ""},
	{"google", "es-ES", "ES"},
	{"google", "it", ""},
	{"google", "pt", ""},
	{"google", "pt-BR", "BR"},
	{"google", "nl", ""},
	{"google", "pl", ""},
	{"google", "ru", ""},
	{"google", "tr", ""},
	{"google", "uk", ""},
	{"google", "zh", ""},
	{"google", "zh-CN", "HK"},
	{"google", "zh-TW", "TW"},
	{"google", "ja", ""},
	{"google", "ko", ""},
	{"google", "ar", ""},
	{"google", "hi", ""},
	{"google", "sv", ""},
	{"google", "no", ""},
	{"google", "da", ""},
	{"google", "fi", ""},
	{"google", "cs", ""},
	{"google", "el", ""},
	{"google", "he", ""},
	{"google", "hu", ""},
	{"google", "id", ""},
	{"google", "ro", ""},
	{"google", "th", ""},
	{"google", "vi", ""},
	{"google", "fa", ""},
	{"google", "bn", ""},
	{"google", "nb-NO", "NO"},
	{"google", "nn-NO", "NO"},
	// bing
	{"bing", "en", ""},
	{"bing", "en-US", "en-us"},
	{"bing", "en-GB", "en-gb"},
	{"bing", "de", ""},
	{"bing", "de-DE", "de-de"},
	{"bing", "de-AT", "de-at"},
	{"bing", "fr", ""},
	{"bing", "fr-FR", "fr-fr"},
	{"bing", "es", ""},
	{"bing", "es-ES", "es-es"},
	{"bing", "it", ""},
	{"bing", "pt", ""},
	{"bing", "pt-BR", "pt-br"},
	{"bing", "nl", ""},
	{"bing", "pl", ""},
	{"bing", "ru", ""},
	{"bing", "tr", ""},
	{"bing", "uk", ""},
	{"bing", "zh", ""},
	{"bing", "zh-CN", "zh-cn"},
	{"bing", "zh-TW", "zh-tw"},
	{"bing", "ja", ""},
	{"bing", "ko", ""},
	{"bing", "ar", ""},
	{"bing", "hi", ""},
	{"bing", "sv", ""},
	{"bing", "no", ""},
	{"bing", "da", ""},
	{"bing", "fi", ""},
	{"bing", "cs", ""},
	{"bing", "el", ""},
	{"bing", "he", ""},
	{"bing", "hu", ""},
	{"bing", "id", ""},
	{"bing", "ro", ""},
	{"bing", "th", ""},
	{"bing", "vi", ""},
	{"bing", "fa", ""},
	{"bing", "bn", ""},
	{"bing", "nb-NO", "nb-no"},
	{"bing", "nn-NO", "nn-no"},
	// duckduckgo
	{"duckduckgo", "en", ""},
	{"duckduckgo", "en-US", "us-en"},
	{"duckduckgo", "en-GB", "uk-en"},
	{"duckduckgo", "de", ""},
	{"duckduckgo", "de-DE", "de-de"},
	{"duckduckgo", "de-AT", "at-de"},
	{"duckduckgo", "fr", ""},
	{"duckduckgo", "fr-FR", "fr-fr"},
	{"duckduckgo", "es", ""},
	{"duckduckgo", "es-ES", "es-es"},
	{"duckduckgo", "it", ""},
	{"duckduckgo", "pt", ""},
	{"duckduckgo", "pt-BR", "br-pt"},
	{"duckduckgo", "nl", ""},
	{"duckduckgo", "pl", ""},
	{"duckduckgo", "ru", ""},
	{"duckduckgo", "tr", ""},
	{"duckduckgo", "uk", ""},
	{"duckduckgo", "zh", ""},
	{"duckduckgo", "zh-CN", "cn-zh"},
	{"duckduckgo", "zh-TW", "tw-tzh"},
	{"duckduckgo", "ja", ""},
	{"duckduckgo", "ko", ""},
	{"duckduckgo", "ar", ""},
	{"duckduckgo", "hi", ""},
	{"duckduckgo", "sv", ""},
	{"duckduckgo", "no", ""},
	{"duckduckgo", "da", ""},
	{"duckduckgo", "fi", ""},
	{"duckduckgo", "cs", ""},
	{"duckduckgo", "el", ""},
	{"duckduckgo", "he", ""},
	{"duckduckgo", "hu", ""},
	{"duckduckgo", "id", ""},
	{"duckduckgo", "ro", ""},
	{"duckduckgo", "th", ""},
	{"duckduckgo", "vi", ""},
	{"duckduckgo", "fa", ""},
	{"duckduckgo", "bn", ""},
	{"duckduckgo", "nb-NO", "no-no"},
	{"duckduckgo", "nn-NO", ""},
	// brave
	{"brave", "en", ""},
	{"brave", "en-US", "us"},
	{"brave", "en-GB", "gb"},
	{"brave", "de", ""},
	{"brave", "de-DE", "de"},
	{"brave", "de-AT", "at"},
	{"brave", "fr", ""},
	{"brave", "fr-FR", "fr"},
	{"brave", "es", ""},
	{"brave", "es-ES", "es"},
	{"brave", "it", ""},
	{"brave", "pt", ""},
	{"brave", "pt-BR", "br"},
	{"brave", "nl", ""},
	{"brave", "pl", ""},
	{"brave", "ru", ""},
	{"brave", "tr", ""},
	{"brave", "uk", ""},
	{"brave", "zh", ""},
	{"brave", "zh-CN", "cn"},
	{"brave", "zh-TW", "tw"},
	{"brave", "ja", ""},
	{"brave", "ko", ""},
	{"brave", "ar", ""},
	{"brave", "hi", ""},
	{"brave", "sv", ""},
	{"brave", "no", ""},
	{"brave", "da", ""},
	{"brave", "fi", ""},
	{"brave", "cs", ""},
	{"brave", "el", ""},
	{"brave", "he", ""},
	{"brave", "hu", ""},
	{"brave", "id", ""},
	{"brave", "ro", ""},
	{"brave", "th", ""},
	{"brave", "vi", ""},
	{"brave", "fa", ""},
	{"brave", "bn", ""},
	{"brave", "nb-NO", "no"},
	{"brave", "nn-NO", "no"},
	// wikipedia
	{"wikipedia", "en", ""},
	{"wikipedia", "en-US", ""},
	{"wikipedia", "en-GB", ""},
	{"wikipedia", "de", ""},
	{"wikipedia", "de-DE", ""},
	{"wikipedia", "de-AT", ""},
	{"wikipedia", "fr", ""},
	{"wikipedia", "fr-FR", ""},
	{"wikipedia", "es", ""},
	{"wikipedia", "es-ES", ""},
	{"wikipedia", "it", ""},
	{"wikipedia", "pt", ""},
	{"wikipedia", "pt-BR", ""},
	{"wikipedia", "nl", ""},
	{"wikipedia", "pl", ""},
	{"wikipedia", "ru", ""},
	{"wikipedia", "tr", ""},
	{"wikipedia", "uk", ""},
	{"wikipedia", "zh", ""},
	{"wikipedia", "zh-CN", "zh"},
	{"wikipedia", "zh-TW", "zh"},
	{"wikipedia", "ja", ""},
	{"wikipedia", "ko", ""},
	{"wikipedia", "ar", ""},
	{"wikipedia", "hi", ""},
	{"wikipedia", "sv", ""},
	{"wikipedia", "no", ""},
	{"wikipedia", "da", ""},
	{"wikipedia", "fi", ""},
	{"wikipedia", "cs", ""},
	{"wikipedia", "el", ""},
	{"wikipedia", "he", ""},
	{"wikipedia", "hu", ""},
	{"wikipedia", "id", ""},
	{"wikipedia", "ro", ""},
	{"wikipedia", "th", ""},
	{"wikipedia", "vi", ""},
	{"wikipedia", "fa", ""},
	{"wikipedia", "bn", ""},
	{"wikipedia", "nb-NO", ""},
	{"wikipedia", "nn-NO", ""},
	// mojeek
	{"mojeek", "en", ""},
	{"mojeek", "en-US", "us"},
	{"mojeek", "en-GB", "gb"},
	{"mojeek", "de", ""},
	{"mojeek", "de-DE", "de"},
	{"mojeek", "de-AT", "at"},
	{"mojeek", "fr", ""},
	{"mojeek", "fr-FR", "fr"},
	{"mojeek", "es", ""},
	{"mojeek", "es-ES", "es"},
	{"mojeek", "it", ""},
	{"mojeek", "pt", ""},
	{"mojeek", "pt-BR", "br"},
	{"mojeek", "nl", ""},
	{"mojeek", "pl", ""},
	{"mojeek", "ru", ""},
	{"mojeek", "tr", ""},
	{"mojeek", "uk", ""},
	{"mojeek", "zh", ""},
	{"mojeek", "zh-CN", ""},
	{"mojeek", "zh-TW", ""},
	{"mojeek", "ja", ""},
	{"mojeek", "ko", ""},
	{"mojeek", "ar", ""},
	{"mojeek", "hi", ""},
	{"mojeek", "sv", ""},
	{"mojeek", "no", ""},
	{"mojeek", "da", ""},
	{"mojeek", "fi", ""},
	{"mojeek", "cs", ""},
	{"mojeek", "el", ""},
	{"mojeek", "he", ""},
	{"mojeek", "hu", ""},
	{"mojeek", "id", ""},
	{"mojeek", "ro", ""},
	{"mojeek", "th", ""},
	{"mojeek", "vi", ""},
	{"mojeek", "fa", ""},
	{"mojeek", "bn", ""},
	{"mojeek", "nb-NO", "no"},
	{"mojeek", "nn-NO", "no"},
	// qwant
	{"qwant", "en", ""},
	{"qwant", "en-US", "en_US"},
	{"qwant", "en-GB", "en_GB"},
	{"qwant", "de", ""},
	{"qwant", "de-DE", "de_DE"},
	{"qwant", "de-AT", "de_AT"},
	{"qwant", "fr", ""},
	{"qwant", "fr-FR", "fr_FR"},
	{"qwant", "es", ""},
	{"qwant", "es-ES", "es_ES"},
	{"qwant", "it", ""},
	{"qwant", "pt", ""},
	{"qwant", "pt-BR", ""},
	{"qwant", "nl", ""},
	{"qwant", "pl", ""},
	{"qwant", "ru", ""},
	{"qwant", "tr", ""},
	{"qwant", "uk", ""},
	{"qwant", "zh", ""},
	{"qwant", "zh-CN", "zh_CN"},
	{"qwant", "zh-TW", ""},
	{"qwant", "ja", ""},
	{"qwant", "ko", ""},
	{"qwant", "ar", ""},
	{"qwant", "hi", ""},
	{"qwant", "sv", ""},
	{"qwant", "no", ""},
	{"qwant", "da", ""},
	{"qwant", "fi", ""},
	{"qwant", "cs", ""},
	{"qwant", "el", ""},
	{"qwant", "he", ""},
	{"qwant", "hu", ""},
	{"qwant", "id", ""},
	{"qwant", "ro", ""},
	{"qwant", "th", ""},
	{"qwant", "vi", ""},
	{"qwant", "fa", ""},
	{"qwant", "bn", ""},
	{"qwant", "nb-NO", "nb_NO"},
	{"qwant", "nn-NO", ""},
	// startpage
	{"startpage", "en", ""},
	{"startpage", "en-US", "en_US"},
	{"startpage", "en-GB", "en-GB_GB"},
	{"startpage", "de", ""},
	{"startpage", "de-DE", "de_DE"},
	{"startpage", "de-AT", "de_AT"},
	{"startpage", "fr", ""},
	{"startpage", "fr-FR", "fr_FR"},
	{"startpage", "es", ""},
	{"startpage", "es-ES", "es_ES"},
	{"startpage", "it", ""},
	{"startpage", "pt", ""},
	{"startpage", "pt-BR", "pt-BR_BR"},
	{"startpage", "nl", ""},
	{"startpage", "pl", ""},
	{"startpage", "ru", ""},
	{"startpage", "tr", ""},
	{"startpage", "uk", ""},
	{"startpage", "zh", ""},
	{"startpage", "zh-CN", "zh-CN_CN"},
	{"startpage", "zh-TW", "zh-TW_TW"},
	{"startpage", "ja", ""},
	{"startpage", "ko", ""},
	{"startpage", "ar", ""},
	{"startpage", "hi", ""},
	{"startpage", "sv", ""},
	{"startpage", "no", ""},
	{"startpage", "da", ""},
	{"startpage", "fi", ""},
	{"startpage", "cs", ""},
	{"startpage", "el", ""},
	{"startpage", "he", ""},
	{"startpage", "hu", ""},
	{"startpage", "id", ""},
	{"startpage", "ro", ""},
	{"startpage", "th", ""},
	{"startpage", "vi", ""},
	{"startpage", "fa", ""},
	{"startpage", "bn", ""},
	{"startpage", "nb-NO", "no_NO"},
	{"startpage", "nn-NO", ""},
}

func TestLanguageLookups(t *testing.T) {
	testLookups(t, languageCases, Language)
}

func TestRegionLookups(t *testing.T) {
	testLookups(t, regionCases, Region)
}

func testLookups(t *testing.T, cases []lookupCase, lookup func(engine, locale string) (string, bool)) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.engine+"/"+tc.locale, func(t *testing.T) {
			got, ok := lookup(tc.engine, tc.locale)
			switch {
			case tc.want == "":
				if ok {
					t.Fatalf("%s gave %q, want no value", tc.locale, got)
				}
			case !ok:
				t.Fatalf("%s gave no value, want %q", tc.locale, tc.want)
			case got != tc.want:
				t.Fatalf("%s gave %q, want %q", tc.locale, got, tc.want)
			}
		})
	}
}

func TestGet(t *testing.T) {
	for _, engine := range []string{"google", "bing", "duckduckgo", "brave", "wikipedia", "mojeek", "qwant", "startpage"} {
		table, ok := Get(engine)
		if !ok {
			t.Fatalf("Get(%q): not found", engine)
		}
		if len(table.Languages)+len(table.Regions) == 0 {
			t.Fatalf("Get(%q): empty table", engine)
		}
	}

	// Not every engine publishes both kinds of table: bing, qwant and startpage
	// only have region values here, brave only a country code.
	for engine, wantLanguages := range map[string]bool{
		"google":     true,
		"bing":       false,
		"duckduckgo": true,
		"brave":      false,
		"wikipedia":  true,
		"mojeek":     true,
		"qwant":      false,
		"startpage":  false,
	} {
		table, _ := Get(engine)
		if got := len(table.Languages) > 0; got != wantLanguages {
			t.Errorf("Get(%q): language table present = %v, want %v", engine, got, wantLanguages)
		}
	}

	for _, unknown := range []string{"", "   ", "googlebook", "bing.com", "not_an_engine"} {
		table, ok := Get(unknown)
		if ok {
			t.Errorf("Get(%q): found a table, want not found", unknown)
		}
		if table.Languages != nil || table.Regions != nil {
			t.Errorf("Get(%q): returned a non-zero Table, want the zero value", unknown)
		}
	}

	// The image/news variants share their parent's table.  settings.yml spells
	// them with underscores, upstream's JSON with spaces or dots; all of those
	// have to work.
	for alias, parent := range map[string]string{
		"google_images":     "google",
		"google images":     "google",
		"google.images":     "google",
		"bing_images":       "bing",
		"bing_news":         "bing",
		"duckduckgo_images": "duckduckgo",
		" GOOGLE ":          "google",
	} {
		aliasTable, ok := Get(alias)
		if !ok {
			t.Fatalf("Get(%q): not found", alias)
		}
		parentTable, ok := Get(parent)
		if !ok {
			t.Fatalf("Get(%q): not found", parent)
		}
		if !reflect.DeepEqual(aliasTable, parentTable) {
			t.Errorf("Get(%q) does not share the table of Get(%q)", alias, parent)
		}
	}
}

func TestEngines(t *testing.T) {
	want := []string{
		"bing", "bing_images", "bing_news", "brave", "duckduckgo", "duckduckgo_images",
		"google", "google_images", "mojeek", "qwant", "startpage", "wikipedia",
	}
	if got := Engines(); !slices.Equal(got, want) {
		t.Fatalf("Engines() = %v, want %v", got, want)
	}
	for _, engine := range Engines() {
		if _, ok := Get(engine); !ok {
			t.Errorf("Engines() lists %q but Get does not know it", engine)
		}
		if len(Locales(engine)) == 0 {
			t.Errorf("Engines() lists %q but it has no locales", engine)
		}
	}
	// A copy, so a caller can sort or truncate what it gets back.
	first := Engines()
	first[0] = "mutated"
	if again := Engines(); again[0] == "mutated" {
		t.Fatal("Engines() returns a slice that shares its backing array")
	}
}

func TestLocales(t *testing.T) {
	google := Locales("google")
	if !slices.IsSorted(google) {
		t.Errorf("Locales(google) is not sorted: %v", google)
	}
	if unique := slices.Compact(slices.Clone(google)); len(unique) != len(google) {
		t.Errorf("Locales(google) has duplicates: %v", google)
	}
	for _, want := range []string{"de", "de-DE", "de-AT", "en", "pt", "zh", "zh-CN", "zh_Hans", "he"} {
		if !slices.Contains(google, want) {
			t.Errorf("Locales(google) is missing %q", want)
		}
	}

	// Locales is exactly the union of the two tables, sorted.
	for _, engine := range Engines() {
		table, _ := Get(engine)
		want := make(map[string]struct{}, len(table.Languages)+len(table.Regions))
		for _, m := range []map[string]string{table.Languages, table.Regions} {
			for locale := range m {
				want[locale] = struct{}{}
			}
		}
		got := Locales(engine)
		if len(got) != len(want) {
			t.Errorf("Locales(%q) returned %d locales, want %d", engine, len(got), len(want))
		}
		if !slices.IsSorted(got) {
			t.Errorf("Locales(%q) is not sorted", engine)
		}
		for _, locale := range got {
			if _, ok := want[locale]; !ok {
				t.Errorf("Locales(%q) returned %q, which is in neither table", engine, locale)
			}
		}
	}

	if !reflect.DeepEqual(Locales("google_images"), Locales("google")) {
		t.Error("an alias does not report its parent's locales")
	}
	if got := Locales("not_an_engine"); got != nil {
		t.Errorf("Locales(not_an_engine) = %v, want nil", got)
	}
	first := Locales("google")
	first[0] = "mutated"
	if slices.Contains(Locales("google"), "mutated") {
		t.Fatal("Locales() returns a slice that shares its backing array")
	}
}

// TestFallbackChain pins the order of the rules -- exact, then canonical
// spelling, then the language alone -- and the cases where a lookup has to give
// up, because a caller's default depends on the difference.
func TestFallbackChain(t *testing.T) {
	languageTests := []lookupCase{
		// exact row
		{"google", "de", "lang_de"},
		{"google", "zh_Hans", "lang_zh-CN"},
		{"wikipedia", "zh", "zh"},
		{"mojeek", "no", "no"},

		// the same row through a sloppier spelling: case is normalised and both
		// separators are accepted, because upstream writes scripts with '_'
		// ("zh_Hant") but territories with '-' ("de-DE")
		{"google", "de-de", "lang_de"},
		{"google", "DE_DE", "lang_de"},
		{"google", "zh-Hant", "lang_zh-TW"},
		{"google", "zh_hant", "lang_zh-TW"},
		{"google", "sr-latn", "lang_sr-ME"},
		{"duckduckgo", "zh-Hant", "zh_TW"},

		// language-only fallback: the engine has rows for the language but not
		// for the territory the user asked for
		{"google", "de-AT", "lang_de"},
		{"google", "zh-TW", "lang_zh-CN"},
		{"duckduckgo", "de-DE", "de_DE"},
		{"wikipedia", "zh-TW", "zh"},

		// no value at all
		{"google", "no", ""},    // upstream keys Norwegian as nb/nn; google.py maps "no" -> "nb" itself
		{"wikipedia", "no", ""}, // same: wikipedia's Norwegian row is nb -> no
		{"bing", "de", ""},      // bing publishes market codes only
		{"qwant", "de", ""},     // qwant publishes locales only
		{"brave", "de", ""},     // brave's language goes into Accept-Language
		{"startpage", "de", ""}, // startpage's language names are not ported
		{"google", "xx", ""},    // unknown language
		{"google", "", ""},      // no locale at all
		// a private-use subtag is not a locale tag, but the language part still
		// resolves -- upstream's babel fallback splits at the first '-' too
		{"google", "en-US-x-private", "lang_en"},
		{"not_an_engine", "de", ""},
	}

	regionTests := []lookupCase{
		{"google", "de-DE", "DE"},
		{"google", "en-US", "US"},
		{"google", "de-CH", "CH"},
		{"google", "zh-CN", "HK"}, // a deliberate upstream alias, see google.py fetch_traits
		{"duckduckgo", "en-GB", "uk-en"},
		{"bing", "en-HK", "en-hk"},
		{"qwant", "de-DE", "de_DE"},
		{"startpage", "en-GB", "en-GB_GB"},
		{"wikipedia", "zh-CN", "zh"}, // every zh variant resolves to the zh wiki
		{"wikipedia", "zh_TW", "zh"},
		{"mojeek", "fr-FR", "fr"},

		// "zh-classical" is a wiki tag upstream, not a locale tag: it is matched
		// verbatim and nothing else about it is normalised
		{"wikipedia", "zh-classical", "zh-classical"},
		{"wikipedia", "zh-CLASSICAL", ""},

		// a region table is keyed by territory, so a bare language never matches
		{"google", "de", ""},
		{"bing", "de", ""},
	}

	testLookups(t, languageTests, Language)
	testLookups(t, regionTests, Region)
}

// TestAllLocale covers upstream's EngineTraits.all_locale: SearXNG's "all"
// language, which engines expect as their own "no preference" value.
func TestAllLocale(t *testing.T) {
	tests := []struct {
		engine string
		want   string
	}{
		{"google", "ZZ"},
		{"bing", "clear"},
		{"duckduckgo", "wt-wt"},
		{"brave", "all"},
		{"wikipedia", ""},
		{"mojeek", ""},
		{"qwant", ""},
		{"startpage", ""},
	}
	lookups := []struct {
		name   string
		lookup func(string, string) (string, bool)
	}{
		{"Language", Language},
		{"Region", Region},
	}
	for _, tc := range tests {
		for _, l := range lookups {
			got, ok := l.lookup(tc.engine, "all")
			if tc.want == "" {
				if ok {
					t.Errorf("%s(%q, all) = %q, want no value", l.name, tc.engine, got)
				}
				continue
			}
			if !ok || got != tc.want {
				t.Errorf("%s(%q, all) = %q, %v, want %q", l.name, tc.engine, got, ok, tc.want)
			}
		}
	}

	// "all" is case insensitive and resolves through the aliases too.
	if got, ok := Language("duckduckgo", "ALL"); !ok || got != "wt-wt" {
		t.Errorf("Language(duckduckgo, ALL) = %q, %v, want wt-wt", got, ok)
	}
	if got, ok := Region("google_images", "all"); !ok || got != "ZZ" {
		t.Errorf("Region(google_images, all) = %q, %v, want ZZ", got, ok)
	}
}

// TestTableEntriesRoundTrip walks the data itself: every row has to be a sane
// locale -> value pair and it has to come back out of the public lookup.
func TestTableEntriesRoundTrip(t *testing.T) {
	for _, engine := range []string{"google", "bing", "duckduckgo", "brave", "wikipedia", "mojeek", "qwant", "startpage"} {
		table, ok := Get(engine)
		if !ok {
			t.Fatalf("Get(%q): not found", engine)
		}

		// A pinned size catches a table that lost rows without losing shape.
		want := tableSizes[engine]
		if got := [2]int{len(table.Languages), len(table.Regions)}; got != want {
			t.Errorf("%s: %d languages / %d regions, want %v", engine, got[0], got[1], want)
		}

		shape := valueShapes[engine]
		tables := []struct {
			kind   string
			table  map[string]string
			shape  *regexp.Regexp
			lookup func(string, string) (string, bool)
		}{
			{"Languages", table.Languages, shape.languages, Language},
			{"Regions", table.Regions, shape.regions, Region},
		}
		for _, m := range tables {
			if len(m.table) > 0 && m.shape == nil {
				t.Errorf("%s: no value shape pinned for %s", engine, m.kind)
				continue
			}
			// Go rejects duplicate keys in a map literal at compile time, so the
			// risk left is two spellings of one locale ("de-DE" and "de-de"),
			// which would make a lookup depend on normalisation order.
			spellings := make(map[string]string, len(m.table))
			for locale, value := range m.table {
				if locale == "" || value == "" {
					t.Errorf("%s %s: empty locale or value (%q -> %q)", engine, m.kind, locale, value)
					continue
				}
				if strings.TrimSpace(locale) != locale || strings.TrimSpace(value) != value {
					t.Errorf("%s %s: %q -> %q carries whitespace", engine, m.kind, locale, value)
				}
				if !m.shape.MatchString(value) {
					t.Errorf("%s %s: %q -> %q does not look like this engine's vocabulary", engine, m.kind, locale, value)
				}

				canonical := canonicalLocale(locale)
				switch {
				case canonical == "":
					// Exactly one upstream key is a wiki tag, not a locale tag.
					if locale != "zh-classical" {
						t.Errorf("%s %s: %q is not a locale tag", engine, m.kind, locale)
					}
				case canonical != locale:
					t.Errorf("%s %s: %q is not spelled the way SearXNG spells it (%q)", engine, m.kind, locale, canonical)
				}
				if other, dup := spellings[canonical]; dup {
					t.Errorf("%s %s: %q and %q are the same locale", engine, m.kind, other, locale)
				}
				spellings[canonical] = locale

				if got, ok := m.lookup(engine, locale); !ok || got != value {
					t.Errorf("%s %s: lookup of its own key %q = %q, %v, want %q", engine, m.kind, locale, got, ok, value)
				}
				sloppy := strings.ToLower(strings.ReplaceAll(locale, "_", "-"))
				if got, ok := m.lookup(engine, sloppy); !ok || got != value {
					t.Errorf("%s %s: lookup of %q = %q, %v, want %q", engine, m.kind, sloppy, got, ok, value)
				}
			}
		}
	}
}

// TestRequestedLocaleCoverage holds the package to the reason it exists: the
// locales the porting plan lists have to reach the engines.  google is the
// reference engine because it publishes both kinds of table.
func TestRequestedLocaleCoverage(t *testing.T) {
	for _, locale := range requestedLocales {
		if _, ok := Language("google", locale); !ok && locale != "no" {
			t.Errorf("Language(google, %q): no value", locale)
		}
		if strings.Contains(locale, "-") {
			if _, ok := Region("google", locale); !ok {
				t.Errorf("Region(google, %q): no value", locale)
			}
		}
	}
	// "no" is the one exception: upstream's keys are babel tags and Norwegian is
	// nb (google.py itself maps google's "no" option to "nb").  Nothing is lost:
	// the canonical tags resolve, and mojeek publishes a literal "no" row.
	for _, engine := range []string{"google", "duckduckgo", "wikipedia", "mojeek"} {
		if _, ok := Language(engine, "nb"); !ok {
			t.Errorf("Language(%q, nb): no value", engine)
		}
	}
	if code, ok := Language("mojeek", "no"); !ok || code != "no" {
		t.Errorf("Language(mojeek, no) = %q, %v, want no", code, ok)
	}
}

func TestCanonicalLocale(t *testing.T) {
	tests := []struct{ in, want string }{
		{"de", "de"},
		{"de-DE", "de-DE"},
		{"de-de", "de-DE"},
		{"DE_at", "de-AT"},
		{" de-DE ", "de-DE"},
		{"fil-PH", "fil-PH"},
		{"zh", "zh"},
		{"zh-CN", "zh-CN"},
		{"zh_Hant", "zh_Hant"},
		{"zh-Hant", "zh_Hant"},
		{"zh-hant-tw", "zh_Hant-TW"},
		{"es-419", "es-419"},
		{"all", "all"},
		{"x", ""},
		{"", ""},
		{"toolong", ""},
		{"123", ""},
		{"zh-classical", ""},
		{"zh-Hant-CN-x-private", ""},
		{"zh-CN-Hant", ""},
		{"en_US_POSIX", ""},
	}
	for _, tc := range tests {
		got := canonicalLocale(tc.in)
		if got != tc.want {
			t.Errorf("canonicalLocale(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if again := canonicalLocale(got); again != got {
			t.Errorf("canonicalLocale(%q) = %q is not a fixed point", tc.in, again)
		}
	}
}

// tableSizes pins every ported table, counted from the upstream JSON after the
// same language filter that produced data.go.
var tableSizes = map[string][2]int{
	"google":     {50, 206},
	"bing":       {0, 257},
	"duckduckgo": {47, 61},
	"brave":      {0, 46},
	"wikipedia":  {45, 7},
	"mojeek":     {19, 197},
	"qwant":      {0, 39},
	"startpage":  {0, 62},
}

// valueShapes pins the vocabulary each engine is known to use, so that a value
// taken from another engine's column (or a name where a code belongs) is caught.
var valueShapes = map[string]struct {
	languages *regexp.Regexp
	regions   *regexp.Regexp
}{
	"google":     {googleLanguage, upperCountryCode}, // lr=lang_XX, cr/gl=XX
	"bing":       {nil, bingMarket},                  // mkt=de-de
	"duckduckgo": {localeWithRegion, digraphPair},    // ad=de_DE, kl=de-de
	"brave":      {nil, countryCode},                 // country=de
	"wikipedia":  {wikiTag, wikiTag},                 // <tag>.wikipedia.org
	"mojeek":     {bareLanguage, countryCode},        // lb=de, arc=de
	"qwant":      {nil, localeWithRegion},            // locale=de_DE
	"startpage":  {nil, startpageLocale},             // country=de_DE
}

var (
	googleLanguage   = regexp.MustCompile("^lang_[a-z]{2,3}(-[A-Z]{2})?$")
	upperCountryCode = regexp.MustCompile("^[A-Z]{2}$")
	countryCode      = regexp.MustCompile("^[a-z]{2}$")
	bingMarket       = regexp.MustCompile("^[a-z]{2,3}-[a-z]{2}$")
	digraphPair      = regexp.MustCompile("^[a-z]{2,3}-[a-z]{2,3}$")
	localeWithRegion = regexp.MustCompile("^[a-z]{2,3}_[A-Z]{2}$")
	bareLanguage     = regexp.MustCompile("^[a-z]{2,3}$")
	wikiTag          = regexp.MustCompile("^[a-z]{2,3}(-[a-z]+)?$")
	startpageLocale  = regexp.MustCompile("^[a-z]{2,3}(-[A-Z]{2})?_[A-Z]{2}$")
)

// requestedLocales is the coverage list from the porting plan, plus the
// canonical Norwegian tags upstream actually uses.
var requestedLocales = []string{
	"en", "en-US", "en-GB", "de", "de-DE", "de-AT", "fr", "fr-FR", "es", "es-ES",
	"it", "pt", "pt-BR", "nl", "pl", "ru", "tr", "uk", "zh", "zh-CN", "zh-TW",
	"ja", "ko", "ar", "hi", "sv", "no", "da", "fi", "cs", "el", "he", "hu", "id",
	"ro", "th", "vi", "fa", "bn", "nb-NO", "nn-NO",
}
