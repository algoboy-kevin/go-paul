# the prometheus evidence shape

`paul gen` reads the prometheus store from a saved `/metrics` body — the text exposition a scraper sees — and
nothing else. There is no JSON shape to document here because the shape is the format Prometheus already
defines: this file records the subset paul relies on, so an operator knows what a dumped exposition has to contain
to be usable as evidence.

```
# HELP http_requests_total HTTP requests served.
# TYPE http_requests_total counter
# UNIT http_requests_total count
http_requests_total{route="/orders"} 1204
```

## What paul reads

| line | meaning for the verdict |
|---|---|
| `# TYPE <family> <type>` | the family's type (`counter`, `gauge`, `histogram`, `summary`, or `untyped` when the line is absent) |
| `# UNIT <family> <unit>` | the unit the exposition states; optional, and paul never invents one |
| `# HELP <family> …` | ignored: a description is not evidence of existence |
| `<sample>{<labels>} <value>` | one series; the family exists when at least one of its series is exposed |
| `# EOF` | end of the exposition; everything before it is read |

A **family** is one metric: `http_requests_total`. A **series** is one label set of it:
`http_requests_total{route="/orders"}`. `le` and `quantile` are excluded from the label set and from the series
count, because they vary inside one histogram or summary series and counting them would multiply one series into
hundreds.

The reading reports exactly two things: the family exists (at least one series was exposed), and how many distinct
series it had — the number a `cardinality_bound` is checked against.

## What it cannot read

An unobserved vector writes **nothing at all**: no `# HELP`, no `# TYPE`, no sample. So a family that is absent
from an exposition may exist and simply have no series yet. That is why a run whose only extractor is `--lang
scrape` is a **partial view** and never calls an absent family `missing` (R5.4), and why `--lang go` — which sees
the declarations too — is what turns genuine absence into `missing`.

The text format carries **no timestamp**. The moment a saved exposition was taken is therefore the run's as-of
(`--verdict-as-of`, or the moment `gen` ran); there is no per-artefact time to prefer, unlike the JSON dumps, which
may carry `as_of`. Date an old capture with `--verdict-as-of` at the moment it was scraped.

A malformed line stops the run and names the line: a series silently skipped here would read as an absent one,
which is exactly the false claim paul exists to prevent.

## Where it comes from

Either a saved file (`curl -s localhost:9090/metrics > metrics.txt`) or an `http(s)` URL, which is the exposition
reader's pre-existing ability. A saved file is the first-class input (R4.3): a tape read next month resolves
against the exposition captured with it, not against a live service that has moved on.
