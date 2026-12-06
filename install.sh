#!/bin/bash
set -e

echo "Installing Sam Linux Terminal..."

# 1. Binaries ko system PATH mein copy karein
sudo cp sam_linux /usr/local/bin/sam_linux
sudo cp sam_term /usr/local/bin/sam_term
sudo chmod +x /usr/local/bin/sam_linux /usr/local/bin/sam_term

# 2. System-trusted applications folder mein .desktop file banayein (No Untrusted Warning)
sudo tee /usr/share/applications/sam-terminal.desktop > /dev/null << 'DESKTOP'
[Desktop Entry]
Version=1.0
Type=Application
Name=Sam Linux Terminal
Comment=Custom Go Terminal Emulator and Shell
Exec=/usr/local/bin/sam_term %F
Icon=utilities-terminal
Terminal=false
Categories=System;TerminalEmulator;Utility;
MimeType=text/plain;text/x-python;text/x-shellscript;application/x-executable;application/json;text/csv;inode/directory;application/octet-stream;
StartupNotify=true
DESKTOP

sudo chmod 644 /usr/share/applications/sam-terminal.desktop
sudo update-desktop-database /usr/share/applications || true

# 3. Desktop shortcut banayein aur XFCE trusted checksum mark karein
if [ -d "$HOME/Desktop" ]; then
    cp /usr/share/applications/sam-terminal.desktop "$HOME/Desktop/"
    chmod +x "$HOME/Desktop/sam-terminal.desktop"
    if command -v gio >/dev/null 2>&1; then
        CHECKSUM=$(sha256sum "$HOME/Desktop/sam-terminal.desktop" | awk '{print $1}')
        gio set -t string "$HOME/Desktop/sam-terminal.desktop" metadata::xfce-exe-checksum "$CHECKSUM" || true
        gio set -t string "$HOME/Desktop/sam-terminal.desktop" metadata::trusted true || true
    fi
fi

echo "Done! Ab Sam Linux Terminal bina kisi warning ke launch hoga."
