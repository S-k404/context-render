#!/bin/sh
# Build ctx and copy it to ~/.local/bin. Nothing else on the system is touched.
set -eu

cd "$(dirname "$0")"
dest="${HOME}/.local/bin"

go build -trimpath -o bin/ctx ./cmd/ctx
mkdir -p "$dest"
# Copy beside the target, then rename: overwriting a running binary in place
# makes macOS kill it on the next start.
cp bin/ctx "$dest/.ctx.new"
mv -f "$dest/.ctx.new" "$dest/ctx"
echo "installed $dest/ctx"

case ":${PATH}:" in
*":${dest}:"*) ;;
*) echo "add it to your PATH, for example:  export PATH=\"\$HOME/.local/bin:\$PATH\"" ;;
esac
