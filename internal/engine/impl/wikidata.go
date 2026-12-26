package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// wikidata uses Wikibase's entity search (wbsearchentities). It answers with
// items, not documents: every hit is a Q-id with a label and a one line
// description, which is exactly what a metasearch "knowledge" hit needs.
//
// The language parameter is strict: a code the API does not know makes it
// answer {"error":{"code":"badvalue"}} instead of results, so Request only
// forwards codes from wikidataTermLanguages and falls back to English.
type wikidata struct{ *engine.Base }

func init() {
	engine.Register("wikidata", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &wikidata{Base: engine.NewBase(cfg, engine.Info{
			Name:       "wikidata",
			Key:        "wikidata",
			Shortcut:   "wd",
			Categories: engine.JoinCategories("general"),
			Paging:     false,
			Language:   true,
			Weight:     1.0,
		})}, nil
	})
}

// wikidataUA identifies the client the way Wikimedia's robot policy asks for.
// The rotated browser user agents in netx are answered with HTTP 429
// ("We suspect this request is automated") by the Wikimedia edge.
const wikidataUA = "metasucherengine/1.0 (+https://github.com/metasucherengine; metasearch engine)"

// wikidataTermLanguages is the set of language codes Wikidata accepts for
// wbsearchentities, taken verbatim on 2026-12-26 from
//
//	https://www.wikidata.org/w/api.php?action=query&meta=wbcontentlanguages&wbclcontext=term&format=json
//
// Codes outside this set (xx, qqx, ...) are rejected with "badvalue".
const wikidataTermLanguages = `aa aae ab abr abs ace acf acm ady ady-cyrl aeb aeb-arab aeb-latn af agq aig ak aln als alt am ami
an ang ann anp apc ar arc arn arq ary arz as ase ast atj av avk awa ay az azb ba bag ban ban-bali
bar bas bat-smg bax bbc bbc-latn bbj bcc bci bcl bdr be be-tarask be-x-old bew bfd bfw bg bgc bgn bh
bho bi bjn bkc bkh bkm blk bm bn bo bol bpy bqi bqz br brh bs btm bto bug bug-bugi bxr byv ca cak
cal cbk-zam ccp cdo cdo-hant cdo-latn ce ceb ch chn cho chr chy ckb cnh co cop cps cpx cpx-hans
cpx-hant cpx-latn cr crh crh-cyrl crh-latn crh-ro cs csb cu cv cy da dag de de-at de-ch de-formal
dga din diq dlg dsb dso dtp dty dua dv dz ee efi egl el eml en en-ca en-gb en-us eo es es-419
es-formal et eto etu eu ewo ext fa fat ff fi fit fiu-vro fj fkv fmp fo fon fr frc frp frr frs fur
fvr fy ga gaa gag gan gan-hans gan-hant gcf gcr gd gju-arab gju-deva gl gld glk gn gom gom-deva
gom-latn gor got gpe grc gsw gu guc gur guw gv gya ha hak hak-hans hak-hant hak-latn haw he hi hif
hif-latn hil hke hno ho hoc hoc-latn hr hrx hsb hsn ht hu hu-formal hy hyw hz ia iba ibb id ie ig
igl ii ik ike-cans ike-latn ilo inh io is isu isv isv-cyrl isv-latn it iu ja jam jbo jut jv jv-java
ka kaa kab kai kaj kbd kbd-cyrl kbp kcg kea ker kg kge kgg kha khw ki kiu kj kjh kjp kk kk-arab
kk-cn kk-cyrl kk-kz kk-latn kk-tr kl km kn knc ko ko-kp koi kr krc kri krj krl ks ks-arab ks-deva
ksf ksh ksw ku ku-arab ku-latn kum kus kv kw ky la lad lb lbe lem lez lfn lg li lij liv ljp lki lkt
lld lmo ln lns lo loz lrc lt ltg lua lus luz lv lzh lzz mad mag mai map-bms mcn mcp mdf mg mh mhr mi
min mk ml mn mnc mnc-latn mnc-mong mni mnw mo mos mr mrh mrj ms ms-arab mt mua mui mul mus mwl my
myv mzn na nah nan nan-hani nan-hant nan-latn-pehoeji nan-latn-tailo nap nb nds nds-nl ne new ng nge
nia nit niu nl nl-informal nla nmg nmz nn nnh nnz no nod nog nov nqo nr nrm nso nup nv ny nyn nyo
nys oc ojb olo om or os osa-latn ota pa pag pam pap pap-aw pcd pcm pdc pdt pfl pi pih pl pms pnb pnt
ppl prg ps pt pt-br pwn qu quc qug rgn rif rki rm rmc rmf rmy rn ro roa-rup roa-tara rsk ru rue rup
ruq ruq-cyrl ruq-latn rut rw rwr ryu sa sah sas sat sc scn sco sd sdc sdh se se-fi se-no se-se sei
ses sg sgs sh sh-cyrl sh-latn shi shi-latn shi-tfng shn shy shy-latn si simple sjd sje sju sk skr
skr-arab sl sli sm sma smj smn sms sn so sq sr sr-ec sr-el srn sro srq ss st stq sty su sv sva sw
syl szl szy ta tay tcy tdd te tet tg tg-cyrl tg-latn th thq ti tig tk tl tly tly-cyrl tn to tok tpi
tpv tr tru trv ts tt tt-cyrl tt-latn ttj tum tvu tw ty tyv tzm udm ug ug-arab ug-latn uk ur uz
uz-cyrl uz-latn ve vec vep vi vls vmf vmw vo vot vro vut wa wal war wes wls wlx wo wuu wuu-hans
wuu-hant wya xal xh xmf xsy yas yat yav ybb yi yo yrl yua yue yue-hans yue-hant za zea zgh zgh-latn
zh zh-classical zh-cn zh-hans zh-hant zh-hk zh-min-nan zh-mo zh-my zh-sg zh-tw zh-yue zu`

// wikidataLanguageSet indexes wikidataTermLanguages for lookup.
var wikidataLanguageSet = func() map[string]struct{} {
	out := make(map[string]struct{}, 700)
	for _, code := range strings.Fields(wikidataTermLanguages) {
		out[code] = struct{}{}
	}
	return out
}()

// wikidataLang resolves the query language to a code the API accepts, or "en".
// A regional code ("en-GB", "zh-CN") is used as is when Wikidata terms exist
// for it and falls back to its base language otherwise.
func wikidataLang(language string) string {
	lang := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(language)), "_", "-")
	switch lang {
	case "", "auto", "all":
		return "en"
	}
	if _, ok := wikidataLanguageSet[lang]; ok {
		return lang
	}
	if base, _, found := strings.Cut(lang, "-"); found {
		if _, ok := wikidataLanguageSet[base]; ok {
			return base
		}
	}
	return "en"
}

func (w *wikidata) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	args := url.Values{}
	args.Set("action", "wbsearchentities")
	args.Set("search", q.Query)
	args.Set("language", wikidataLang(q.Language))
	args.Set("uselang", "en")
	args.Set("type", "item")
	args.Set("limit", "20")
	args.Set("format", "json")

	req := netx.NewRequest(http.MethodGet, "https://www.wikidata.org/w/api.php?"+args.Encode())
	req.SetHeader("User-Agent", wikidataUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// wikidataSearch is the wbsearchentities payload.
type wikidataSearch struct {
	Search []struct {
		ID          string `json:"id"`
		Label       string `json:"label"`
		Description string `json:"description"`
		ConceptURI  string `json:"concepturi"`
	} `json:"search"`
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

func (w *wikidata) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api wikidataSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("wikidata: parse error: %w", err)
	}
	if api.Error != nil {
		return nil, fmt.Errorf("wikidata: %s: %s", api.Error.Code, engine.CleanSpace(api.Error.Info))
	}

	out := &engine.Results{}
	for _, item := range api.Search {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		title := engine.CleanSpace(item.Label)
		if title == "" {
			title = id
		}
		content := engine.CleanSpace(item.Description)
		if content == "" {
			content = "Wikidata item " + id
		}
		out.Add(w.Info().Name, models.Result{
			URL:     "https://www.wikidata.org/wiki/" + url.PathEscape(id),
			Title:   title,
			Content: content,
		})
	}
	return out, nil
}
