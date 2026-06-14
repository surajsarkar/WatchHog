#!/usr/bin/env bash
set -e

# Watchtower Installation Script
# curl -sSL https://raw.githubusercontent.com/surajsarkar/watchtower/main/install.sh | sudo bash

REPO="surajsarkar/watchtower"
BIN_DIR="/usr/local/bin"
BINARY="watchtower"
SYSTEMD_DIR="/etc/systemd/system"

echo "========================================"
echo "    Installing Watchtower"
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

echo "-> Downloading Watchtower $LATEST_RELEASE for $OS-$ARCH..."
TAR_URL="https://github.com/$REPO/releases/download/$LATEST_RELEASE/${BINARY}_${LATEST_RELEASE#v}_${OS}_${ARCH}.tar.gz"

TMP_DIR=$(mktemp -d)
curl -sSL "$TAR_URL" -o "$TMP_DIR/watchtower.tar.gz"

echo "-> Extracting..."
tar -xzf "$TMP_DIR/watchtower.tar.gz" -C "$TMP_DIR"
mv "$TMP_DIR/$BINARY" "$BIN_DIR/$BINARY"
chmod +x "$BIN_DIR/$BINARY"

rm -rf "$TMP_DIR"

echo "-> Checking default API port (9099)..."
API_PORT=9099
if ss -tln | grep -q ":9099 "; then
    echo "Warning: Port 9099 is already in use by another application."
    read -p "Please enter a custom port for Watchtower API: " API_PORT
fi

if [ -n "$SUDO_USER" ]; then
    USER_HOME="/home/$SUDO_USER"
else
    USER_HOME="$HOME"
fi

WATCHTOWER_DIR="$USER_HOME/.watchtower"
mkdir -p "$WATCHTOWER_DIR"

if [ "$API_PORT" != "9099" ]; then
    echo "-> Configuring Watchtower to use port $API_PORT..."
    # Simple JSON update, creating file if it doesn't exist
    if [ ! -f "$WATCHTOWER_DIR/config.json" ]; then
        echo "{\"api_port\": $API_PORT}" > "$WATCHTOWER_DIR/config.json"
    else
        # Very basic sed to replace or append api_port
        if grep -q '"api_port"' "$WATCHTOWER_DIR/config.json"; then
            sed -i "s/\"api_port\": [0-9]*/\"api_port\": $API_PORT/" "$WATCHTOWER_DIR/config.json"
        else
            sed -i "s/^{/{\n  \"api_port\": $API_PORT,/" "$WATCHTOWER_DIR/config.json"
        fi
    fi
fi
if [ -n "$SUDO_USER" ]; then
    chown -R "$SUDO_USER:$SUDO_USER" "$WATCHTOWER_DIR"
fi

echo "-> Installing systemd service..."

cat <<EOF > "$SYSTEMD_DIR/watchtower.service"
[Unit]
Description=Watchtower System Monitor Daemon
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
  sed -i 's/User=.*/User=root/' "$SYSTEMD_DIR/watchtower.service"
  sed -i 's/Group=.*/Group=root/' "$SYSTEMD_DIR/watchtower.service"
  sed -i 's|Environment="HOME=.*"|Environment="HOME=/root"|' "$SYSTEMD_DIR/watchtower.service"
fi

systemctl daemon-reload
systemctl enable watchtower
systemctl restart watchtower

echo "-> Setting up 'wtop' alias..."

ALIAS_CMD="alias wtop='watchtower ui'"

for rc_file in "$USER_HOME/.bashrc" "$USER_HOME/.zshrc"; do
    if [ -f "$rc_file" ]; then
        if ! grep -q "alias wtop=" "$rc_file"; then
            echo "" >> "$rc_file"
            echo "# Watchtower quick access" >> "$rc_file"
            echo "$ALIAS_CMD" >> "$rc_file"
        fi
    fi
done

echo ""
echo "========================================"
echo "    Watchtower Installed Successfully!  "
echo "========================================"
echo "-> The daemon is now running in the background."
echo "-> To view the dashboard, simply type: wtop"
