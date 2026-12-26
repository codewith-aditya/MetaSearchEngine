# Engines

Snapshot: **2026-12-26 21:07 UTC** — 83 engines configured, 70 enabled,
13 disabled, 0 configured without a compiled implementation.
84 engine types are registered in `internal/engine/impl`.

Per-category engine counts (enabled only): it 19, general 18, repos 13, science 12, scientific publications 9, web 7, files 6, images 6, news 5, music 4, videos 4, social media 3, map 2.

Weights follow the measurement in [ENGINES_QUALITY.md](ENGINES_QUALITY.md).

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

Disabled engines are disabled on purpose: their upstream operator gates scripted
clients behind bot protection, the API refuses the shared egress, or the
measured latency is too high for a default fan-out. The comment above each entry
in `settings.yml` says which one it hit.

## Re-check this table

```bash
grep -rho 'engine.Register("[a-z_]*"' internal/engine/impl | sort -u
./metasucherengine -c settings.yml -d 2>&1 | grep "not implemented"
```
