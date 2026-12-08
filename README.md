# Bar-Stock & Sheet Nesting Optimizer

A free, single-binary tool for sawing, laser, waterjet, plasma and press shops: a **1D bar-cutting solver** and a **2D rectangular sheet-nesting solver** that lay out the day's parts to leave as little scrap as possible, keep usable offcuts apart from scrap, and report **material cost per part**.

It runs on your own machine, serves a small web interface from the binary itself, and keeps the job in one local JSON file. Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines.

Explainer and worked example: <https://sreenivas-sadhu-prabhakara.github.io/bar-stock-sheet-nesting-optimizer/>

## What it does

- **Bar cutting (1D).** List the stock you could cut from — full bars, remnants, several lengths, each with a price and how many are in the rack — and the day's parts with lengths and quantities. The tool picks which parts come from which bar, groups identical bars into patterns ("cut 2 bars like this"), and gives the position of every cut.
- **Sheet nesting (2D).** The same for rectangular parts on plate and sheet: several sheet sizes with prices and quantities, a gap between parts, an edge margin, and per part whether it may be turned 90° or must follow the grain.
- **Offcuts kept vs scrap.** Set the shortest offcut worth keeping. Anything at or above it goes back in the rack and its share of the price is credited, not charged to the job.
- **Material cost per part.** Each bar's price (less any kept offcut) is shared over its parts by length; each sheet's by area. The column adds up exactly to the plan's net material cost, in paise or centavos.
- **Cut list CSV out, part list CSV in.** Paste `name,length_mm,qty` or `name,width_mm,height_mm,qty,rotate` from a spreadsheet; download the plan as a cut list.
- **Says what it could not cut** — a part longer than any bar, a part that fits no sheet, a rack that runs out — with the reason.

### How the solvers work

- **Bars:** three strategies on every job, keeping the plan that cuts most pieces, then costs least net, then uses fewest bars, then leaves least scrap. (1) *Best-fill patterns*: for each stock length, an exact bounded subset-sum (dynamic programming, to the millimetre) finds the combination of remaining parts that fills it best; the cheapest per millimetre of parts is cut as many times as quantities allow; repeat. (2) *First fit decreasing* and (3) *best fit decreasing*, each followed by swapping every bar down to the cheapest stock that still holds it. With a single stock length the plan also states the fewest bars any plan could use.
- **Sheets:** *maximal rectangles* placement, sheet by sheet, trying every stock size against four part orders and three placement rules (best short side fit, best area fit, bottom-left) and keeping the sheet that buys the most part area for its price.

## Who it's for

Small job shops in India and the Philippines that cut parts from stock — gate and grille fabricators, furniture frame makers, bar-cutting service centres, laser/plasma/waterjet job shops, sheet-metal and press shops cutting blanks — where whoever plans the cuts also quotes the job and runs the machine.

## The named rules it implements

No statute or standard governs cut planning, and this tool cites none. The rules it implements are arithmetic, and each is tested:

| Rule | How the tool applies it |
| --- | --- |
| Regulation | **None applies.** No rates, fees or thresholds are built in; every number is the shop's own. |
| Kerf per cut | *n* pieces need *n* cuts, or *n*−1 when they fill the bar exactly; a remainder thinner than one kerf is consumed by the last cut. Each pattern accounts for its bar exactly: parts + kerf + trim + offcut = bar length. |
| End trim | Squared off the start of every bar before the first part; counted as loss. |
| Sheet gap and margin | Parts are at least the gap apart; none enters the edge margin. |
| Offcut kept | An offcut at least the threshold long (bars), or the largest uncut rectangle whose shorter side reaches it (sheets), is a remnant; its share of the stock price, by length or area, is credited. |
| Cost per part | Stock price less remnant credit, split over that bar's parts by length (sheet's by area) using largest-remainder rounding, so the parts add up exactly to the net cost. Money is integer minor units throughout; no floating point. |

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
go build -o bar-stock-sheet-nesting-optimizer .
./bar-stock-sheet-nesting-optimizer

# or straight from source
go run .

# a different port or data file
./bar-stock-sheet-nesting-optimizer -addr 127.0.0.1:8137 -data ~/cutting-job.json
```

Then open <http://127.0.0.1:8080/>. Under **Data & settings**, *Load the worked example* fills in a sample fabrication job (with made-up prices).

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./bar-stock-sheet-nesting-optimizer-data.json` | Path to the local data file. |

Tests: `gofmt -l .` (empty), `go vet ./...`, `go test ./...`.

Layout: `internal/nest/` is the pure solver package (money, bar solver, sheet solver, CSV) with its tests; `store.go` is the atomic JSON file store; `server.go` the local JSON API; `web/` the embedded interface; `docs/` the GitHub Pages explainer.

### Where your data is stored

In the single JSON file named by `-data`: stock lists, part lists, settings and currency. Written with owner-only permissions, atomically (temporary file, then rename). The tool makes **no outbound network call of any kind** — no account, telemetry, analytics, update check, or third-party script or font.

## Scope and accuracy

- **Heuristics, not proofs.** The bar solver matched the exhaustively-proven minimum on all 150 small random jobs in the test suite, but on large jobs neither solver proves its plan is the best possible. Check the cut list before you cut.
- **Rectangles only.** No true-shape or irregular nesting, no common-line cutting. Sheet layouts are **not restricted to guillotine cuts** — fine for laser, plasma, waterjet and punching; on a shear or panel saw, check each layout can be reached with edge-to-edge cuts.
- **Your numbers.** No material prices, kerf table or density table ship with the tool. Measure your own kerf. Prices are used as typed: no GST/VAT is added, and price per kilogram is not converted to price per bar — work out the bar price first.
- **One sheet offcut per sheet.** Only the largest qualifying uncut rectangle on each sheet is credited as a remnant; other leftover space is counted as scrap.
- **Limits per solve:** lengths up to 100 m, kerf/gap up to 50 mm, 500 rows per list, 20,000 bar pieces or 3,000 sheet pieces. Split larger jobs.
- No G-code or DXF output, no machine connection, no stock inventory beyond the job's own list.
- The worked example's prices are invented for illustration and are not market rates.

## Licence

MIT. Part of Open MSME.
