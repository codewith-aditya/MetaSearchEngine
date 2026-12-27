# Engines

Snapshot: **2026-12-27 06:13 UTC** — 193 engines configured, **169 enabled**,
24 disabled, 0 without a compiled adapter. 171 engine
types are registered in `internal/engine/impl`.

Per-category engine counts (enabled only): it 41, general 38, science 24, images 21, repos 21, scientific publications 16, videos 15, files 14, news 12, music 10, web 8, social media 6, map 3.

| Engine | key | shortcut | categories | paging | weight | default | implementation |
|---|---|---|---|---|---|---|---|
| google | google | go | general, web | yes | 1 | enabled | google.go |
| bing | bing | bi | general, web | yes | 1.15 | enabled | bing.go |
| duckduckgo | duckduckgo | ddg | general, web | no | 1.15 | enabled | duckduckgo.go |
| brave | brave | br | general, web | yes | 1 | enabled | brave.go |
| wikipedia | wikipedia | wp | general, science | yes | 0.8 | enabled | wikipedia.go |
| qwant | qwant | qw | general, web | no | 1 | disabled | qwant.go |
| yahoo | yahoo | yh | general, web | no | 1 | disabled | yahoo.go |
| mojeek | mojeek | mj | general, web | no | 1 | disabled | mojeek.go |
| startpage | startpage | sp | general, web | no | 1 | disabled | startpage.go |
| wikisource | wikisource | ws | general, files | yes | 0.8 | enabled | wikisource.go |
| wikiquote | wikiquote | wq | general | yes | 0.8 | enabled | wikiquote.go |
| wikidata | wikidata | wd | general | no | 1 | disabled | wikidata.go |
| wikiversity | wikiversity | wv | general | yes | 1 | enabled | wikiversity.go |
| gutenberg | gutenberg | pg | files, general | yes | 0.55 | enabled | gutenberg.go |
| rightdao | rightdao | rd | general, web | yes | 1.15 | enabled | rightdao.go |
| seznam | seznam | szn | general, web | yes | 1 | enabled | seznam.go |
| mwmbl | mwmbl | mwm | general, web | no | 1 | enabled | mwmbl.go |
| bing images | bing_images | bii | images | yes | 1 | enabled | bing_images.go |
| google images | google_images | goi | images | no | 1 | enabled | google_images.go |
| wikimedia commons | wikimedia_commons | wc | images, files | yes | 1 | enabled | wikimedia_commons.go |
| openverse | openverse | opv | images | yes | 1 | enabled | openverse.go |
| duckduckgo images | duckduckgo_images | ddi | images | no | 1 | disabled | duckduckgo_images.go |
| bing news | bing_news | bin | news | yes | 1 | enabled | bing_news.go |
| hackernews | hackernews | hn | it, news | yes | 1 | enabled | hackernews.go |
| wikinews | wikinews | wk | news | yes | 0.6 | enabled | wikinews.go |
| github | github | gh | it, repos | yes | 1 | enabled | github.go |
| gitlab | gitlab | gl | it, repos | no | 1 | enabled | gitlab.go |
| stackoverflow | stackoverflow | so | it | yes | 1.15 | enabled | stackoverflow.go |
| stackexchange | stackexchange | se | it | yes | 1.15 | enabled | stackexchange.go |
| npm | npm | npm | it, repos | yes | 1.15 | enabled | npm.go |
| crates | crates | crt | it, repos | yes | 1 | enabled | crates.go |
| dockerhub | dockerhub | dh | it, repos | yes | 1 | enabled | dockerhub.go |
| rubygems | rubygems | rg | it, repos | yes | 1 | enabled | rubygems.go |
| packagist | packagist | pk | it, repos | yes | 1 | enabled | packagist.go |
| nuget | nuget | ng | it, repos | yes | 1 | enabled | nuget.go |
| pypi | pypi | pypi | it, repos | no | 1 | disabled | pypi.go |
| maven | maven | mvn | it, repos | yes | 1 | enabled | maven.go |
| hex | hex | hex | it, repos | yes | 1 | enabled | hex.go |
| luarocks | luarocks | lrc | it, repos | no | 1 | enabled | luarocks.go |
| metacpan | metacpan | cpan | it, repos | yes | 1 | enabled | metacpan.go |
| gopkg | gopkg | gopkg | it, repos | no | 1 | enabled | gopkg.go |
| arxiv | arxiv | arx | science, scientific publications | yes | 1 | enabled | arxiv.go |
| crossref | crossref | cr | science, scientific publications | yes | 1 | enabled | crossref.go |
| pubmed | pubmed | pm | science | yes | 1 | enabled | pubmed.go |
| europepmc | europepmc | epmc | science, scientific publications | yes | 1 | enabled | europepmc.go |
| doi | doi | doi | science, scientific publications | no | 1 | enabled | doi.go |
| dblp | dblp | dblp | science | yes | 1 | disabled | dblp.go |
| openalex | openalex | oa | science, scientific publications | yes | 1 | enabled | openalex.go |
| semantic scholar | semantic_scholar | ss | science, scientific publications | no | 1 | disabled | semantic_scholar.go |
| zenodo | zenodo | zen | science | yes | 1 | enabled | zenodo.go |
| doaj | doaj | doaj | science, scientific publications | yes | 1 | enabled | doaj.go |
| hal | hal | hal | science, scientific publications | yes | 1 | enabled | hal.go |
| datacite | datacite | dc | science, scientific publications | yes | 1 | enabled | datacite.go |
| openaire | openaire | oair | science, scientific publications | yes | 1 | disabled | openaire.go |
| core | core | core | science, scientific publications | yes | 1 | enabled | core.go |
| gdelt | gdelt | gd | news | no | 1 | enabled | gdelt.go |
| lemmy | lemmy | ly | social media | yes | 1 | enabled | lemmy.go |
| reddit | reddit | re | social media | no | 1 | disabled | reddit.go |
| dailymotion | dailymotion | dm | videos | yes | 1 | enabled | dailymotion.go |
| vimeo | vimeo | vm | videos | yes | 0.5 | enabled | vimeo.go |
| odysee | odysee | od | videos | yes | 1 | enabled | odysee.go |
| lobsters | lobsters | lob | it, news | yes | 1 | enabled | lobsters.go |
| devto | devto | dt | it | yes | 1 | enabled | devto.go |
| tildes | tildes | ti | social media | no | 1 | enabled | tildes.go |
| discourse | discourse | dc | social media | no | 1 | enabled | discourse.go |
| itunes | itunes | it | music | yes | 1 | enabled | itunes.go |
| deezer | deezer | dz | music | no | 1 | disabled | deezer.go |
| itchio | itchio | itch | general | no | 1 | enabled | itchio.go |
| podcasts | podcasts | pod | music | yes | 1 | enabled | podcasts.go |
| mediaccc | mediaccc | ccc | videos | yes | 1 | enabled | mediaccc.go |
| huggingface | huggingface | hf | it | no | 1 | enabled | huggingface.go |
| internet archive | internet_archive | ia | general, files | yes | 1 | enabled | internet_archive.go |
| standard ebooks | standardebooks | seb | files, general | no | 1 | enabled | standardebooks.go |
| open library | openlibrary | ol | files, general | yes | 1 | enabled | openlibrary.go |
| flickr | flickr | fl | images | yes | 1 | enabled | flickr.go |
| deviantart | deviantart | da | images | no | 1 | enabled | deviantart.go |
| genius | genius | gen | music | no | 1 | enabled | genius.go |
| openstreetmap | openstreetmap | osm | map | no | 1 | enabled | openstreetmap.go |
| photon | photon | ph | map | no | 1 | enabled | photon.go |
| radio browser | radio_browser | rb | music | yes | 1 | enabled | radio_browser.go |
| currency | currency | cur | general | no | 1 | enabled | currency.go |
| timezone | timezone | tz | general | no | 1 | enabled | timezone.go |
| marginalia | marginalia | mg | general | yes | 1 | disabled | marginalia.go |
| wiby | wiby | wy | general | no | 1 | enabled | wiby.go |
| nasa images | nasa | nasa | images | no | 1 | enabled | nasa.go |
| cleveland art | clevelandart | cle | images | yes | 1 | enabled | clevelandart.go |
| wellcome collection | wellcome | wcol | images | yes | 1 | enabled | wellcome.go |
| v&a collection | vam | vam | images | yes | 1 | enabled | vam.go |
| smk (denmark) | smk | smk | images | yes | 1 | enabled | smk.go |
| esahubble | hubble | hst | images | yes | 1 | enabled | hubble.go |
| science museum group | sciencemuseum | smg | images | no | 1 | enabled | sciencemuseum.go |
| ideas (repec) | ideas | ideas | science, scientific publications | yes | 1 | enabled | ideas.go |
| figshare | figshare | fig | science, scientific publications | yes | 0.8 | enabled | figshare.go |
| osf | osf | osf | science, scientific publications | yes | 1 | enabled | osf.go |
| plos | plos | plos | science, scientific publications | yes | 1 | enabled | plos.go |
| ntrs (nasa) | ntrs | ntrs | science, scientific publications | yes | 1 | enabled | ntrs.go |
| dryad | dryad | dryad | science, scientific publications | yes | 1 | enabled | dryad.go |
| inspire hep | inspire | inspire | science, scientific publications | yes | 1 | enabled | inspire.go |
| youtube | youtube | yt | videos | no | 1 | enabled | youtube.go |
| acfun | acfun | acf | videos | no | 1 | enabled | acfun.go |
| bitchute | bitchute | bit | videos | yes | 1 | enabled | bitchute.go |
| brave api | braveapi | braveapi | general | no | 1 | disabled | braveapi.go |
| exa | exaapi | exa | general | no | 1 | disabled | exaapi.go |
| wolfram alpha api | wolframalpha_api | waa | general | no | 1 | disabled | wolframalpha_api.go |
| youtube api | youtube_api | yta | videos, music | no | 1 | disabled | youtube_api.go |
| searxng instance | searxng | sxng | general | no | 1 | disabled | searxng.go |
| torznab | torznab | torznab | files | no | 1 | disabled | torznab.go |
| elasticsearch | elasticsearch | els | general | no | 1 | disabled | elasticsearch.go |
| 360 search | 360search | 360so | general | no | 1 | enabled | 360search.go |
| chinaso news | chinaso | chinaso | news | no | 1 | enabled | chinaso.go |
| naver | naver | nvr | general, web | no | 1 | enabled | naver.go |
| yahoo japan | yahoo_japan | yjp | general | yes | 1 | enabled | yahoo_japan.go |
| baidu | baidu | bd | general | no | 1 | disabled | baidu.go |
| sogou | sogou | sogou | general | no | 1 | disabled | sogou.go |
| yandex | yandex | yd | general | no | 1 | disabled | yandex.go |
| 1337x | 1337x | 1337x | files | yes | 1 | disabled | 1337x.go |
| btdig | btdigg | bt | files | yes | 1 | enabled | btdigg.go |
| pirate bay | piratebay | tpb | files | no | 1 | enabled | piratebay.go |
| knaben | knaben | kbn | files | yes | 1 | enabled | knaben.go |
| rutor | rutor | rut | files | yes | 1 | enabled | rutor.go |
| torrents.csv | torrents_csv | tcsv | files | no | 1 | enabled | torrents_csv.go |
| dmhy | dmhy | dmhy | files | yes | 1 | enabled | dmhy.go |
| encyclosearch | encyclosearch | ecs | general | yes | 1 | enabled | encyclosearch.go |
| yioop | yioop | yio | general | yes | 1 | enabled | yioop.go |
| searchmysite | searchmysite | sms | general | no | 1 | enabled | searchmysite.go |
| rawweb | rawweb | rw | general | yes | 1 | enabled | rawweb.go |
| fynd | fynd | fynd | general | yes | 1 | enabled | fynd.go |
| reloado | reloado | rel | general | yes | 1 | enabled | reloado.go |
| authentic | authentic | aut | general | yes | 1 | enabled | authentic.go |
| wallhaven | wallhaven | wh | images | yes | 1 | enabled | wallhaven.go |
| artstation | artstation | as | images | yes | 1 | enabled | artstation.go |
| pixiv | pixiv | px | images | yes | 1 | enabled | pixiv.go |
| openclipart | openclipart | ocl | images | no | 1 | enabled | openclipart.go |
| stocksnap | stocksnap | snp | images | no | 1 | enabled | stocksnap.go |
| pxhere | pxhere | pxh | images | yes | 1 | enabled | pxhere.go |
| yandex images | yandex_images | yxi | images | no | 1 | enabled | yandex_images.go |
| bbc news | bbc | bbc | news | yes | 1 | enabled | bbc.go |
| the conversation | theconversation | conv | news | yes | 1 | enabled | theconversation.go |
| techcrunch | techcrunch | tc | news, it | yes | 1 | enabled | techcrunch.go |
| phys.org | physorg | phys | news, science | yes | 1 | enabled | physorg.go |
| 9to5mac | 9to5mac | 9to5 | news, it | yes | 1 | enabled | 9to5mac.go |
| spaceflight news | spaceflightnews | sfn | news, science | yes | 1 | enabled | spaceflightnews.go |
| invidious | invidious | iv | videos | yes | 1 | enabled | invidious.go |
| piped | piped | pp | videos | no | 1 | enabled | piped.go |
| peertube | peertube | pt | videos | yes | 1 | enabled | peertube.go |
| sepiasearch | sepiasearch | sps | videos | yes | 1 | enabled | sepiasearch.go |
| bilibili | bilibili | bil | videos | yes | 1 | enabled | bilibili.go |
| rutube | rutube | rt | videos | yes | 1 | enabled | rutube.go |
| bing videos | bing_videos | biv | videos | yes | 1 | enabled | bing_videos.go |
| musicbrainz | musicbrainz | mb | music | yes | 0.5 | enabled | musicbrainz.go |
| audius | audius | aud | music | yes | 1 | enabled | audius.go |
| libre.fm | librefm | lfm | music | no | 0.6 | enabled | librefm.go |
| internet archive audio | archive_audio | iaa | music | yes | 1 | enabled | archive_audio.go |
| mixcloud | mixcloud | mc | music | yes | 1 | enabled | mixcloud.go |
| aur | aur | aur | it, repos | no | 1 | enabled | aur.go |
| flathub | flathub | flathub | it, repos | no | 1 | enabled | flathub.go |
| snapcraft | snapcraft | snap | it, repos | no | 1 | enabled | snapcraft.go |
| debian packages | debian | deb | it, repos | no | 1 | enabled | debian.go |
| alpine packages | alpine | alp | it, repos | yes | 1 | enabled | alpine.go |
| arch linux packages | archlinux | arch | it, repos | no | 1 | enabled | archlinux.go |
| clojars | clojars | clj | it, repos | yes | 1 | enabled | clojars.go |
| sourcegraph | sourcegraph | sg | it, repos | no | 1 | enabled | sourcegraph.go |
| wiktionary (definitions) | wiktionary | wikt | general | no | 1 | enabled | wiktionary.go |
| wikibooks (books) | wikibooks | wb | general, files | no | 1 | enabled | wikibooks.go |
| wikivoyage (travel) | wikivoyage | wvoy | general | no | 1 | enabled | wikivoyage.go |
| wikispecies (taxa) | wikispecies | wsp | general, science | no | 1 | enabled | wikispecies.go |
| datamuse | datamuse | dmus | general | no | 1 | enabled | datamuse.go |
| dictionary api | dictionaryapi | dict | general | no | 1 | enabled | dictionaryapi.go |
| open-meteo geocoding | openmeteo | meteo | map | no | 1 | enabled | openmeteo.go |
| wikimini | mediawiki | wmini | general | no | 1 | enabled | mediawiki.go |
| arch linux wiki | mediawiki | archw | it | no | 1 | enabled | mediawiki.go |
| nixos wiki | mediawiki | nixw | it | no | 1 | enabled | mediawiki.go |
| minecraft wiki | mediawiki | mcw | general | no | 1 | enabled | mediawiki.go |
| wikicommons files | mediawiki | wcf | files | no | 1 | enabled | mediawiki.go |
| wikicommons images | mediawiki | wci | images | no | 1 | enabled | mediawiki.go |
| wikicommons audio | mediawiki | wca | music | no | 1 | enabled | mediawiki.go |
| wikicommons videos | mediawiki | wcv | videos | no | 1 | enabled | mediawiki.go |
| askubuntu | stackexchange | au | it | no | 1 | enabled | stackexchange.go |
| superuser | stackexchange | su | it | no | 1 | enabled | stackexchange.go |
| serverfault | stackexchange | sf | it | no | 1 | enabled | stackexchange.go |
| math.stackexchange | stackexchange | math | science | no | 1 | enabled | stackexchange.go |
| physics.stackexchange | stackexchange | phys | science | no | 1 | enabled | stackexchange.go |
| unix.stackexchange | stackexchange | unix | it | no | 1 | enabled | stackexchange.go |
| security.stackexchange | stackexchange | sec | it | no | 1 | enabled | stackexchange.go |
| english.stackexchange | stackexchange | eng | general | no | 1 | enabled | stackexchange.go |
| discuss.python | discourse | py | it | no | 1 | enabled | discourse.go |
| rust users | discourse | rust | it | no | 1 | enabled | discourse.go |
| hugging face forums | discourse | hff | it | no | 1 | enabled | discourse.go |
| golang forum | discourse | gof | it | no | 1 | enabled | discourse.go |
| home assistant community | discourse | hac | it | no | 1 | enabled | discourse.go |
| lemmy.ml | lemmy | lml | social media | no | 1 | enabled | lemmy.go |
| lemmy.world | lemmy | lmw | social media | no | 1 | enabled | lemmy.go |
| beehaw | lemmy | bh | social media | no | 1 | enabled | lemmy.go |

Disabled engines are off for a reason: a bot wall, a dead endpoint, an expired
free tier, or a credential the operator must supply. The comment above each entry
in `settings.yml` says which one. Every parser keeps an offline fixture test, and
archived captures are labelled as such inside the test file.

Still missing from SearXNG's catalogue: [ENGINE_COVERAGE.md](ENGINE_COVERAGE.md),
grouped by porting route.
