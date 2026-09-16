# Hand-written fixtures

Six files, used by the worked examples in the README and by anyone who wants to
see each kind of finding without typing one out.

| Files | What it shows |
|---|---|
| `clean.conf` + `clean.log` | a set that covers its log, compiles, fires and fills every field it declares — no findings at all, exit status 0 |
| `nginx.conf` + `access.log` | an ordinary run: lines falling through in two shapes, a pattern that never fired, a declared field that never arrives |
| `broken.txt` + `service.log` | a pattern that this engine cannot build and a pattern the library does not carry — neither counted as dead weight |
| `conditional.conf` + `service.log` | a configuration with a branch in it, which carries no coverage figure at all |
