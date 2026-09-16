# The browser interface

Three screens over the pricing service:

- **Price a job** — pick rates off the rate card, say how much of each, and see
  what the job comes to, with the rule that changed any quantity named on the
  line it changed.
- **Rate card** — every unit rate and the two whole-job settings. Each row says
  whether its figure is still the placeholder this app shipped with or a number
  you put there.
- **Saved jobs** — what has already been priced, at the figures it was priced
  at.

## Running it

The service serves this interface itself, so the ordinary way to see it is to
build it into the server. For a browser demo with no service behind it, build
with `--dart-define=DEMO=true`: the same screens run against an in-memory
adapter seeded with the values in `db/seed/`, nothing leaves the page, and a
refresh puts every value back.

## The gates

```
flutter analyze   # must report no issues
flutter test      # must be green
```

`flutter test` covers the pricing arithmetic against the same fixtures the Go
tests use, the seeded values against `db/seed/reference.sql`, the contrast of
every colour pairing in the theme in light and dark, and the screens
themselves.

## What it does not do

It holds nothing of its own: every figure comes from the service, and the demo
build holds its figures only until the page is reloaded. There is no account,
no sync and no backup. It shows one profile's data — the one the service is
asked for.
