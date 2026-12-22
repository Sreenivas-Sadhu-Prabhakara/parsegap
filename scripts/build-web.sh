#!/usr/bin/env bash
#
# build-web.sh — build the browser demo and assemble docs/, the page that ships.
#
# Three things happen here, and the second one is the reason this script exists
# rather than a bare `flutter build web`:
#
#   1. The Flutter app is built for the browser with --no-web-resources-cdn, so
#      CanvasKit is vendored into the build instead of being fetched from
#      www.gstatic.com at load time. Without the flag the page makes a
#      third-party request on every visit and shows nothing at all to a visitor
#      who blocks that host.
#
#   2. The landing page is app/web/landing.html, not the index.html Flutter
#      generates: a crawler has to find real text, and a Flutter canvas is not
#      text. Mounting the app into a div on that page means calling
#      _flutter.loader.load({config:{hostElement}}), and that call needs
#      _flutter.buildConfig, which ONLY the generated flutter_bootstrap.js
#      carries. So the generated buildConfig is lifted out of that file and
#      written into the landing page's placeholder. Skip this and the page ships
#      blank below the fold.
#
#   3. sitemap.xml and robots.txt are written from the same site URL the page
#      uses, so the three cannot disagree.
#
# Usage: scripts/build-web.sh
#
# Environment:
#   KARYA_SITE_BASE   origin the built page is served from, without a trailing
#                     slash. Defaults to the GitHub Pages origin implied by the
#                     module path in go.mod.

set -euo pipefail

ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT"

# new-app.sh rewrites the placeholder below to the new app's slug. Until it
# does, the slug is the last element of the module path, which is what the
# template itself is called.
SLUG="parsegap"
case "$SLUG" in
  __APP*) SLUG=$(awk '/^module /{n=split($2,p,"/"); print p[n]; exit}' go.mod) ;;
esac
[ -n "$SLUG" ] || { echo "build-web.sh: cannot work out the slug" >&2; exit 1; }

MODULE=$(awk '/^module /{print $2; exit}' go.mod)
OWNER=$(printf '%s' "$MODULE" | awk -F/ '{ if (NF > 1) print $(NF-1) }' | tr '[:upper:]' '[:lower:]')
[ -n "$OWNER" ] || OWNER="$SLUG"

SITE_BASE="${KARYA_SITE_BASE:-https://${OWNER}.github.io}"
SITE_BASE="${SITE_BASE%/}"
BASE_HREF="/${SLUG}/"
SITE_URL="${SITE_BASE}${BASE_HREF}"
EXPLAINER_URL="${SITE_BASE}/${SLUG}-explained/"

LANDING="app/web/landing.html"
[ -f "$LANDING" ] || { echo "build-web.sh: $LANDING is missing" >&2; exit 1; }

# Flutter copies app/web/ by a depfile of the files it saw on the last build, so
# a file added since (a vendored font, say) is silently left out of an existing
# checkout's build. Removing the old output makes it copy everything again.
rm -rf app/build/web
echo "==> flutter build web  (slug $SLUG, base href $BASE_HREF)"
( cd app && flutter build web --release \
    --no-web-resources-cdn \
    --dart-define=DEMO=true \
    --base-href "$BASE_HREF" )

BUILD="app/build/web"
[ -f "$BUILD/flutter_bootstrap.js" ] || { echo "build-web.sh: $BUILD/flutter_bootstrap.js is missing" >&2; exit 1; }

echo "==> assembling docs/"
rm -rf docs
mkdir -p docs
cp -R "$BUILD"/. docs/

# The landing page is written below; the generated index.html, the copy of the
# landing source Flutter carried through, the build marker and the deprecated
# service worker are not part of what ships.
rm -f docs/index.html docs/landing.html docs/.last_build_id docs/flutter_service_worker.js

# GitHub Pages runs Jekyll unless told not to, and Jekyll drops paths that begin
# with an underscore.
: > docs/.nojekyll

python3 - "$LANDING" "$BUILD/flutter_bootstrap.js" docs/index.html \
         "$BASE_HREF" "$SITE_URL" "$EXPLAINER_URL" <<'PY'
import re, sys

landing, bootstrap, out, base_href, site_url, explainer_url = sys.argv[1:7]

with open(bootstrap, encoding="utf-8") as fh:
    boot = fh.read()

m = re.search(r'_flutter\.buildConfig\s*=\s*(\{.*?\})\s*;', boot, re.S)
if not m:
    sys.exit("build-web.sh: no _flutter.buildConfig in %s" % bootstrap)
config = m.group(1)

if '"useLocalCanvasKit":true' not in re.sub(r'\s+', '', config):
    sys.exit("build-web.sh: the build says useLocalCanvasKit is not true; "
             "CanvasKit would be fetched from a third party")

injected = (
    "\n  if (!window._flutter) { window._flutter = {}; }\n"
    "  _flutter.buildConfig = %s;\n" % config
)

with open(landing, encoding="utf-8") as fh:
    page = fh.read()

if "/*FLUTTER_BUILD_CONFIG*/" not in page:
    sys.exit("build-web.sh: %s has no /*FLUTTER_BUILD_CONFIG*/ placeholder" % landing)

page = page.replace("/*FLUTTER_BUILD_CONFIG*/", injected)
page = page.replace("__BASE_HREF__", base_href)
page = page.replace("__EXPLAINER_URL__", explainer_url)
page = page.replace("__SITE_URL__", site_url)

left = re.findall(r'__[A-Z_]+__', page)
if left:
    sys.exit("build-web.sh: unreplaced placeholder(s): %s" % ", ".join(sorted(set(left))))

with open(out, "w", encoding="utf-8") as fh:
    fh.write(page)
print("    docs/index.html written, with the generated buildConfig injected")
PY

TODAY=$(date -u +%Y-%m-%d)
cat > docs/sitemap.xml <<XML
<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url>
    <loc>${SITE_URL}</loc>
    <lastmod>${TODAY}</lastmod>
    <changefreq>monthly</changefreq>
  </url>
</urlset>
XML

cat > docs/robots.txt <<TXT
User-agent: *
Allow: /

Sitemap: ${SITE_URL}sitemap.xml
TXT

echo "    docs/sitemap.xml and docs/robots.txt written for ${SITE_URL}"
echo "==> done"
