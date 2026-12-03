#!/bin/sh
# Generates netlify-dist/_redirects that proxies every path (API, /healthz)
# to the Render service given in RENDER_URL. Fails the Netlify build when
# RENDER_URL is missing or not https, so a broken proxy is never published.
set -eu

: "${RENDER_URL:?set RENDER_URL to the Render service URL, e.g. https://room-booking-no-agent.onrender.com}"
case "$RENDER_URL" in
  https://*) ;;
  *) echo "RENDER_URL must start with https://" >&2; exit 1 ;;
esac
case "$RENDER_URL" in
  *" "*) echo "RENDER_URL must not contain spaces" >&2; exit 1 ;;
esac

url=${RENDER_URL%/}
out=netlify-dist
mkdir -p "$out"
# 200! = proxy (rewrite), forced even if a file with the same path exists.
printf '/*  %s/:splat  200!\n' "$url" > "$out/_redirects"
echo "netlify: proxying /* -> $url"
