# Engine coverage vs SearXNG

SearXNG ships **361** engine entries. This project configures **83**.
Missing: **310**, grouped by how they can be ported.

| Group | Count | Porting route |
|---|---|---|
| wiki / MediaWiki | 12 | one generic MediaWiki adapter + settings entries |
| torrent / files | 8 | per-engine adapters (HTML/JSON) |
| shopping | 3 | per-engine adapters |
| images / art | 39 | per-engine adapters |
| social / forums | 9 | existing stackexchange/discourse/lemmy adapters via settings |
| video | 31 | instance-based adapters (invidious/piped/peertube) |
| regional | 22 | per-engine adapters, often blocked |
| key / API required | 11 | adapters with api_key, disabled by default |
| misc scrapers | 175 | per-engine adapters or the generic XPath engine |

## wiki / MediaWiki (12)

arch linux wiki, minecraft wiki, nixos wiki, wikibooks, wikicommons.audio, wikicommons.files, wikicommons.images, wikicommons.videos, wikimini, wikispecies, wikivoyage, wiktionary

## torrent / files (8)

1337x, annas archive, bt4g, btdigg, nyaa, piratebay, solidtorrents, z-library

## shopping (3)

ebay, geizhals, shopify stock

## images / art (39)

500px, artic, artstation, baidu images, brave.images, dogpile images, findborg images, findfiles images, flickr_api, google cse images, imgur, luxxle images, mojeek images, naver images, openclipart, pexels, pinterest, pixabay images, privacywall images, purili images, quark images, qwant images, resulthunter images, searchrockit images, sogou images, startpage images, startpage news, startpagina, startpagina images, startpagina news, startpagina videos, swisscows images, tonline images, tusksearch images, unsplash, vuhuv images, wallhaven, yacy images, yandex images

## social / forums (9)

9gag, bitchute, boardreader, lemmy comments, lemmy communities, lemmy posts, lemmy users, mastodon hashtags, mastodon users

## video (31)

360search videos, acfun, bilibili, bing videos, brave.videos, dogpile videos, duckduckgo videos, findborg videos, findfiles videos, fireball videos, google videos, luxxle videos, naver videos, peertube, piped, piped.music, pixabay videos, privacywall videos, qwant videos, rumble, sogou videos, swisscows videos, tonline videos, tusksearch videos, vuhuv, vuhuv videos, xprivo, xprivo news, xprivo videos, youtube, youtube_api

## regional (22)

360search, baidu, baidu kaifa, brave.news, braveapi, chinaso news, dogpile, dogpile news, mojeek news, naver, naver news, qwant news, sogou, sogou wechat, swisscows, swisscows news, yahoo news, yandex, yandex api, yandex music, yep, zapmeta

## key / API required (11)

Torznab EZTV, azure, cloudflareai, elasticsearch, exaapi, google cse, parallelapi, wolframalpha, wolframalpha_api, yacy, yioop

## misc scrapers (175)

1x, abcnyheter, ahmia, alpine linux packages, anaconda, ansa, apk mirror, apple app store, apple maps, askubuntu, astrophysics data system, authentic, avalw, ayo, bandcamp, bitbucket, bpb, cachy os packages, caddy.community, chefkoch, cl0q, codeberg, core.ac.uk, crates.io, crowdview, ddg definitions, deepl, destatis, devicons, dictzone, discuss.python, docker hub, duckduckgo news, duckduckgo weather, duckduckgo web, duden, ecosystems, emojipedia, encyclosearch, erowid, etymonline, fastbot, fdroid, findborg, findborg news, findfiles, findfiles music, findthatmeme, fireball, fireball news, flaticon, free software directory, freesound, frinkiac, fynd, fyyd, gabanza, gentoo, giphy, gitea.com, github code, gmx, goodreads, google news, google play apps, google play movies, google scholar, grokipedia, habrahabr, hoogle, huggingface datasets, huggingface spaces, iconify, il post, imdb, ina, ipernity, iqiyi, iseek, jina, jisho, kavunka demo, keenable, kickass, kozmonavt, kukei, lib.rs, library genesis, libretranslate, lingva, littlelayer, lobste.rs, lucide, luxxle, luxxle news, magnific, mankier, material icons, mdn, media.ccc.de, mediathekviewweb, metacrawler, microsoft learn, mixcloud, moviepilot, mozhi, mymemory translated, national vulnerability database, neocities, neosearch, niconico, ollama, openairedatasets, openairepublications, openlibrary, openmeteo, openrepos, pdbe, pi-hole.community, picjumbo, pixiv, pkg.go.dev, podchaser, privacywall, pub.dev, public domain image archive, purili, purili news, quark, rawweb, readerfunded, reloado, repology, resulthunter, reuters, rottentomatoes, s1search, searchch, searchmysite, searchrockit, searchrockit news, searchzee, searchzee news, seekninja, selfhst icons, senscritique, sepiasearch, sina, soundcloud, sourcehut, springer nature, steam, stocksnap, superuser, tagesschau, tiger, tiger news, tineye, tmdb, tokyotoshokan, tonline, tonline news, tootfinder, torch, tusksearch, tusksearch news, unobtanium, uxwing, voidlinux, wiby, wordnik, woxikon.de synonyme, wttr.in, xonaly, zoo search
