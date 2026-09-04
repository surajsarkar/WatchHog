#!/usr/bin/env bash
set -e

# WatchHog Installation Script
# curl -sSL https://raw.githubusercontent.com/surajsarkar/watchtower/main/install.sh | sudo bash

REPO="surajsarkar/watchtower"
BIN_DIR="/usr/local/bin"
BINARY="watchhog"
SYSTEMD_DIR="/etc/systemd/system"

echo "========================================"
echo "    Installing WatchHog"
echo "========================================"

if [ "$EUID" -ne 0 ]; then 
  echo "Error: Please run this script as root (using sudo)."
  exit 1
fi

# Detect OS and Arch
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
if [ "$ARCH" = "x86_64" ]; then
    ARCH="amd64"
elif [ "$ARCH" = "aarch64" ] || [ "$ARCH" = "arm64" ]; then
    ARCH="arm64"
else
    echo "Error: Unsupported architecture $ARCH"
    exit 1
fi

if [ "$OS" != "linux" ]; then
    echo "Error: This script currently only supports Linux."
    exit 1
fi

# Fetch latest release
echo "-> Fetching latest release info from GitHub..."
LATEST_RELEASE=$(curl -s "https://api.github.com/repos/$REPO/releases/latest" | grep '"tag_name":' | sed -E 's/.*"([^"]+)".*/\1/')

if [ -z "$LATEST_RELEASE" ]; then
    echo "Error: Could not determine latest release. Have you published a GitHub Release yet?"
    exit 1
fi

echo "-> Downloading WatchHog $LATEST_RELEASE for $OS-$ARCH..."
TAR_URL="https://github.com/$REPO/releases/download/$LATEST_RELEASE/${BINARY}_${LATEST_RELEASE#v}_${OS}_${ARCH}.tar.gz"

TMP_DIR=$(mktemp -d)
curl -sSL "$TAR_URL" -o "$TMP_DIR/watchhog.tar.gz"

echo "-> Extracting..."
tar -xzf "$TMP_DIR/watchhog.tar.gz" -C "$TMP_DIR"
mv "$TMP_DIR/$BINARY" "$BIN_DIR/$BINARY"
chmod +x "$BIN_DIR/$BINARY"

# Keep a compatibility symlink for the previous binary name
if [ -e "$BIN_DIR/watchtower" ] && [ ! -L "$BIN_DIR/watchtower" ]; then
    rm -f "$BIN_DIR/watchtower"
fi
ln -sfn "$BIN_DIR/$BINARY" "$BIN_DIR/watchtower"

rm -rf "$TMP_DIR"

echo "-> Checking default API port (9099)..."
API_PORT=9099
if ss -tln | grep -q ":9099 "; then
    echo "Warning: Port 9099 is already in use by another application."
    read -p "Please enter a custom port for WatchHog API: " API_PORT
fi

if [ -n "$SUDO_USER" ]; then
    USER_HOME="/home/$SUDO_USER"
else
    USER_HOME="$HOME"
fi

WATCHHOG_DIR="$USER_HOME/.watchhog"
if [ -d "$USER_HOME/.watchtower" ] && [ ! -e "$WATCHHOG_DIR" ]; then
    echo "-> Migrating config from ~/.watchtower to ~/.watchhog..."
    mv "$USER_HOME/.watchtower" "$WATCHHOG_DIR"
fi
mkdir -p "$WATCHHOG_DIR"

if [ "$API_PORT" != "9099" ]; then
    echo "-> Configuring WatchHog to use port $API_PORT..."
    # Simple JSON update, creating file if it doesn't exist
    if [ ! -f "$WATCHHOG_DIR/config.json" ]; then
        echo "{\"api_port\": $API_PORT}" > "$WATCHHOG_DIR/config.json"
    else
        # Very basic sed to replace or append api_port
        if grep -q '"api_port"' "$WATCHHOG_DIR/config.json"; then
            sed -i "s/\"api_port\": [0-9]*/\"api_port\": $API_PORT/" "$WATCHHOG_DIR/config.json"
        else
            sed -i "s/^{/{\n  \"api_port\": $API_PORT,/" "$WATCHHOG_DIR/config.json"
        fi
    fi
fi
if [ -n "$SUDO_USER" ]; then
    chown -R "$SUDO_USER:$SUDO_USER" "$WATCHHOG_DIR"
fi

echo "-> Installing systemd service..."

# Replace the previous Watchtower unit if it is still installed
if [ -f "$SYSTEMD_DIR/watchtower.service" ]; then
    systemctl disable --now watchtower >/dev/null 2>&1 || true
    rm -f "$SYSTEMD_DIR/watchtower.service"
fi

cat <<EOF > "$SYSTEMD_DIR/watchhog.service"
[Unit]
Description=WatchHog System Monitor Daemon
After=network.target

[Service]
Type=simple
ExecStart=$BIN_DIR/$BINARY daemon
Restart=always
RestartSec=3
User=$SUDO_USER
Group=$SUDO_USER
Environment="HOME=/home/$SUDO_USER"

[Install]
WantedBy=multi-user.target
EOF

# If the user ran as pure root and not via sudo, fallback to root user
if [ -z "$SUDO_USER" ]; then
  sed -i 's/User=.*/User=root/' "$SYSTEMD_DIR/watchhog.service"
  sed -i 's/Group=.*/Group=root/' "$SYSTEMD_DIR/watchhog.service"
  sed -i 's|Environment="HOME=.*"|Environment="HOME=/root"|' "$SYSTEMD_DIR/watchhog.service"
fi

systemctl daemon-reload
systemctl enable watchhog
systemctl restart watchhog

echo "-> Setting up 'wtop' alias..."

ALIAS_CMD="alias wtop='watchhog ui'"

for rc_file in "$USER_HOME/.bashrc" "$USER_HOME/.zshrc"; do
    if [ -f "$rc_file" ]; then
        if grep -q "alias wtop=" "$rc_file"; then
            sed -i "s/alias wtop=.*/alias wtop='watchhog ui'/" "$rc_file"
        else
            echo "" >> "$rc_file"
            echo "# WatchHog quick access" >> "$rc_file"
            echo "$ALIAS_CMD" >> "$rc_file"
        fi
    fi
done

echo ""
echo "========================================"
echo "    WatchHog Installed Successfully!  "
echo "========================================"
echo "-> The daemon is now running in the background."
echo "-> To view the dashboard, simply type: wtop"
