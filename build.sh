#!/bin/bash
set -e

echo "Building sam_linux (shell) and sam_term (X11 terminal)..."
go build -o sam_linux ./cmd/shell
go build -o sam_term ./cmd/terminal
chmod +x sam_linux sam_term
echo "Build successful! Run ./install.sh to install system-wide or PATH=\"\$PWD:\$PATH\" ./sam_term to test."
