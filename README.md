<div align="center">

<img src="docs/banner.svg" alt="marketsmcp: one search, 19 marketplaces" width="100%">

**Let your AI shop around.**<br>
A self-hosted MCP server that searches 19 marketplaces and shops, with a web panel to run it.

[![CI](https://github.com/Cattens-Roses/marketsmcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Cattens-Roses/marketsmcp/actions/workflows/ci.yml)
[![Docker](https://github.com/Cattens-Roses/marketsmcp/actions/workflows/docker.yml/badge.svg)](https://github.com/Cattens-Roses/marketsmcp/actions/workflows/docker.yml)
[![MIT license](https://img.shields.io/badge/license-MIT-ffd21f)](LICENSE)
![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![MCP](https://img.shields.io/badge/MCP-Streamable_HTTP_%2B_stdio-1733c4)

[Quick start](#quick-start) · [Connect your AI](#connect-your-ai) · [Marketplaces](#marketplaces) · [Panel](#the-panel) · [Add a shop](#add-your-favourite-shop) · [Good to know](#good-to-know)

</div>

## Why

Ask *"find me a used ThinkPad T480 under 900 zł near Łódź"* and your AI searches OLX, Allegro Lokalnie
and the rest at once, reads the promising ads and compares them.

- **One small Go binary.** No browser, no database, no API keys. Panel and MCP share port **8733**.
- **One search, many sites.** A site that fails reports its error; the others still answer.
- **You stay in charge.** Switch marketplaces on and off, watch requests, set limits. No restarts.
- **Honest results.** When a filter could not be applied or a site changed its layout, the AI is told so
  instead of getting a misleading "nothing found".
- **Locked by default.** MCP needs a bearer token, the panel a password, and only listing pages on known
  marketplaces can be opened.

## Quick start

**Docker**: the ready-made image, for amd64 and arm64

```sh
docker pull ghcr.io/cattens-roses/marketsmcp:latest
docker run -d --name marketsmcp --restart unless-stopped -p 8733:8733 -v marketsmcp-data:/data ghcr.io/cattens-roses/marketsmcp:latest
docker logs marketsmcp   # shows the panel password, once
```

To update, pull again, remove the container with `docker rm -f marketsmcp` and repeat the `docker run` line.
Your settings stay in the `marketsmcp-data` volume. `latest` is the newest release; `edge` follows the `main` branch.

**Docker Compose**: the same image with a read-only file system and no extra privileges

```sh
git clone https://github.com/Cattens-Roses/marketsmcp
cd marketsmcp
docker compose pull
docker compose up -d             # add --build to build it from source instead
docker compose logs marketsmcp   # shows the panel password, once
```

**Without Docker**: download a program for Linux, Windows or macOS from
[Releases](https://github.com/Cattens-Roses/marketsmcp/releases/latest) and run it, or build it with Go 1.26+:

```sh
git clone https://github.com/Cattens-Roses/marketsmcp
cd marketsmcp
go build -o bin/ .
./bin/marketsmcp
```

Then open <http://localhost:8733> and log in with the printed password.

> [!IMPORTANT]
> Docker publishes the port on your whole network; run without it, the server listens on this machine only.
> Traffic is plain HTTP, so put a TLS reverse proxy in front on any network you do not trust.

## Connect your AI

The panel's **Connection** page has the configuration ready to copy, token included.

```sh
claude mcp add --transport http markets http://localhost:8733/mcp --header "Authorization: Bearer YOUR_TOKEN"
```

<details>
<summary>Clients configured with a JSON file</summary>

```json
{
  "mcpServers": {
    "markets": {
      "type": "http",
      "url": "http://localhost:8733/mcp",
      "headers": { "Authorization": "Bearer YOUR_TOKEN" }
    }
  }
}
```

</details>

<details>
<summary>Clients that only launch local programs (stdio)</summary>

Run `marketsmcp -stdio -data /full/path/to/data`.

</details>

| Tool | What it does |
|---|---|
| `search_listings` | Searches one or more marketplaces by query, price range, city, order and page |
| `get_listing` | Full description, attributes, seller and photos of one offer |
| `list_marketplaces` | Which marketplaces exist and which are on |

```mermaid
flowchart LR
    AI[AI client] -- "MCP + token" --> S
    You -- "panel + password" --> S
    S["marketsmcp :8733<br>search, cache, pacing"]
    S --> A[Classifieds]
    S --> B[Shops]
    S --> C[Cars and parts]
```

## Marketplaces

| | Marketplace | Country | On by default | Price filter and sorting |
|---|---|---|:---:|---|
| **Classifieds** | OLX | PL | ✓ | full, plus city |
| | Allegro Lokalnie, Sprzedajemy.pl | PL | ✓ | full |
| | OLX | PT, RO, BG, UA | | full, plus city |
| | Kleinanzeigen | DE | | full, except highest price first |
| | Marktplaats, 2dehands | NL, BE | | one page at a time |
| **Shops** | Amazon | PL | ✓ | full |
| | Empik, with marketplace sellers | PL | ✓ | one page at a time |
| | Proshop (computers) | PL | ✓ | one page at a time |
| | Kamami (electronic parts) | PL | ✓ | one page at a time |
| | AliExpress | worldwide | ✓ | full, no sorting by date |
| | Amazon | US | | full |
| | Thomann (music gear, prices in PLN) | from DE | | one page at a time |
| **Cars** | Otomoto: cars, and parts as `otomoto.pl/czesci` | PL | | full |

"One page at a time" means the server filters and sorts only the page of results it received.
Results carry a note saying so.

**Is your favourite shop missing?** [Add it with a pull request](#add-your-favourite-shop), from any country.

## The panel

Available in English, Polish, German and Ukrainian.

- **Search**: try any marketplace yourself and see what the AI would get.
- **Network**: request pacing, time limit, and one HTTP, HTTPS or SOCKS5 proxy with a connection test.
- **Results**: default count, words to exclude, hiding sponsored offers, cache time.
- **Logs**: filter, search and download; optionally kept in `marketsmcp.log` (two files of about 5 MB).
- **Version**: shows the running version and whether GitHub has a newer release.
- **Access**: session length and panel password.

## Configuration

| Flag | Variable | Default | |
|---|---|---|---|
| `-addr` | `MARKETSMCP_ADDR` | `127.0.0.1:8733` | `0.0.0.0:8733` serves your network |
| `-data` | `MARKETSMCP_DATA` | `data` | Where `config.json` and logs live |
| `-stdio` | | | Speak MCP on stdin/stdout |
| `-reset-password` | | | Print a new panel password and exit |

Lost the password? Stop the server and run it once with `-reset-password`. With `docker run`:

```sh
docker stop marketsmcp
docker run --rm -v marketsmcp-data:/data ghcr.io/cattens-roses/marketsmcp:latest -reset-password
docker start marketsmcp
```

With Compose:

```sh
docker compose stop
docker compose run --rm marketsmcp -reset-password
docker compose up -d
```

## Good to know

- **Secrets.** `config.json` holds the MCP token and any proxy password in plain text. Logs contain search
  queries but never tokens or passwords.
- **Manners.** Requests identify themselves as `marketsmcp`, wait 1 s between pages of a site and are cached
  for 5 minutes. Check a site's terms before heavy or commercial use.
- **Amazon** sometimes answers with a bot check, amazon.com most of the time. The tool reports it and does not
  try to pass it.
- **Otomoto** needs the car make to match every word: "audi a4", not "a4 avant".
- **Thomann** opens a category for general words such as "guitar" and refuses quick bursts of requests.
- **AliExpress** product pages give only a title and photo; searches do include prices and ratings.
- **Update check.** Opening Settings asks the GitHub API for the newest release, at most every 6 hours and through
  your proxy if one is set. Nothing is installed automatically.
- **Fonts** in the panel come from Google Fonts; offline it uses system ones.
- **stdio** processes keep their own logs, which reach only the log file.

<details>
<summary><b>Shops that are not supported, and why</b></summary>

| Shop | Why |
|---|---|
| Allegro (allegro.pl) | CAPTCHA for automated clients; its search API is open to verified applications only |
| Temu | Sends automated clients a page without products |
| Vinted, Media Expert, Erli, Arena, Kaufland, MediaMarkt, eBay | Bot check or refusal |
| Notino | Worked once, then refused every request |
| x-kom, Morele, Ceneo, RTV Euro AGD, Komputronik, Leroy Merlin, Castorama | robots.txt disallows automated search |
| Subito, Blocket, FINN | robots.txt forbids automated access without written permission |

This project does not disguise itself as a browser or work around such checks.

</details>

## Add your favourite shop

Pull requests with new marketplaces are very welcome: local classifieds, niche shops, any country.
One shop is usually one small Go type, with no network code to write.

1. **Check that the site allows it.** Its robots.txt must not disallow the search and offer pages, and they must
   load for a plain HTTP client. The [list of unsupported shops](#good-to-know) may save you some time.
2. **Implement `Provider`** in `internal/market`: build the search URL, then parse the results and the offer
   page. `proshop` in [`more.go`](internal/market/more.go) is a good one to copy.
3. **Register it** in `All()` in [`market.go`](internal/market/market.go).
4. **Describe it** for the panel: a `d.<id>` text in each file in `internal/app/web/lang`. Not fluent in all four?
   Say so in the pull request.
5. **Test it**: add short HTML samples to [`more_test.go`](internal/market/more_test.go), then run the tests below,
   including the live one.

When a page looks unfamiliar, return `errFormat` rather than an empty result, so the AI never mistakes a broken
parser for "nothing found". Code that gets around CAPTCHAs, bot checks or robots.txt will not be merged.

Not a programmer? [Open an issue](https://github.com/Cattens-Roses/marketsmcp/issues/new) with a link to the shop.

## Development

```sh
go test ./...
MARKETSMCP_LIVE=1 go test -count=1 -run Live -v ./internal/market   # contacts the real sites
```

- **New language**: translate a copy of `internal/app/web/lang/en.json` and add its code to `LANGS` in
  `internal/app/web/app.js`. Tests catch missing texts.
- **New release**: push a tag such as `v0.2.0`. Workflows publish binaries for Linux, Windows and macOS, and an
  image for amd64 and arm64 at `ghcr.io/cattens-roses/marketsmcp`.

## License and credits

[MIT](LICENSE). Contributions are accepted under the same license.

The OLX part is adapted from [olx-mcp](https://github.com/l-margiela/olx-mcp) by Łukasz Margiela (MIT);
see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
