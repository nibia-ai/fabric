#!/usr/bin/env bash
#
# NIBIA Fabric — Debian Installer
# Installs NIBIA Controller, Agent, and CLI from source.
#
# Repository: https://github.com/K3ndev/fabric
#
# Usage (as root):
#   sudo bash nibia-debian-install.sh
#

set -euo pipefail

###############################################################################
# Configuration
###############################################################################
readonly REPO_URL="https://github.com/K3ndev/fabric"
readonly REPO_DIR="/opt/nibia-fabric"
readonly INSTALL_PREFIX="/usr/local"
readonly BIN_DIR="${INSTALL_PREFIX}/bin"
readonly CONTROLLER_STATE_DIR="/var/lib/nibia/controller"
readonly AGENT_STATE_DIR="/var/lib/nibia/agent"
readonly SERVICE_USER="nibia"

readonly LISTEN_ADDR="0.0.0.0:8080"
readonly SECURE_ADDR="0.0.0.0:8443"
readonly RELAY_ADDR="0.0.0.0:9443"

###############################################################################
# Helpers
###############################################################################
log()  { printf '[nibia-install] %s\n' "$*"; }
err()  { printf '[nibia-install] ERROR: %s\n' "$*" >&2; exit 1; }

require_root() {
    if [[ "$(id -u)" -ne 0 ]]; then
        err "This script must be run as root. Use: sudo bash $0"
    fi
}

###############################################################################
# 1. Install system packages
###############################################################################
install_packages() {
    log "Updating package lists..."
    apt-get update -qq

    log "Installing required packages..."
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq \
        curl \
        ca-certificates \
        git \
        build-essential \
        ufw \
        tar \
        gzip \
        xz-utils
}

###############################################################################
# 2. Install Go 1.23.x
###############################################################################
install_go() {
    if command -v go >/dev/null 2>&1; then
        local go_ver
        go_ver="$(go version | awk '{print $3}' | sed 's/go//')"
        log "Go ${go_ver} already installed."
        return
    fi

    local arch
    arch="$(uname -m)"
    case "$arch" in
        aarch64|arm64)  go_arch="arm64"  ;;
        armv7l|armv7)   go_arch="armv6l" ;;
        x86_64|amd64)   go_arch="amd64"  ;;
        i386|i686)      go_arch="386"    ;;
        *)              err "Unsupported architecture: $arch" ;;
    esac

    readonly GO_VERSION="1.23.2"
    local go_tar="go${GO_VERSION}.linux-${go_arch}.tar.gz"
    local go_url="https://go.dev/dl/${go_tar}"

    log "Installing Go ${GO_VERSION} for ${go_arch}..."
    curl -fsSL -o "/tmp/${go_tar}" "${go_url}"
    rm -rf /usr/local/go
    tar -C /usr/local -xzf "/tmp/${go_tar}"
    rm -f "/tmp/${go_tar}"

    cat > /etc/profile.d/go.sh <<'EOF'
export PATH=$PATH:/usr/local/go/bin
EOF

    export PATH=$PATH:/usr/local/go/bin
    log "Go installed: $(go version)"
}

###############################################################################
# 3. Clone repo and build binaries
###############################################################################
build_binaries() {
    log "Cloning repository from ${REPO_URL}..."
    if [[ -d "${REPO_DIR}" ]]; then
        rm -rf "${REPO_DIR}"
    fi
    git clone --depth 1 "${REPO_URL}" "${REPO_DIR}"

    cd "${REPO_DIR}"

    log "Building nibia, nibia-controller, nibia-agent..."
    go build -trimpath -buildvcs=false -o /tmp/nibia          ./cmd/nibia
    go build -trimpath -buildvcs=false -o /tmp/nibia-controller ./cmd/nibia-controller
    go build -trimpath -buildvcs=false -o /tmp/nibia-agent      ./cmd/nibia-agent

    log "Installing binaries to ${BIN_DIR}..."
    mkdir -p "${BIN_DIR}"
    install -m 0755 /tmp/nibia          "${BIN_DIR}/nibia"
    install -m 0755 /tmp/nibia-controller "${BIN_DIR}/nibia-controller"
    install -m 0755 /tmp/nibia-agent    "${BIN_DIR}/nibia-agent"

    rm -f /tmp/nibia /tmp/nibia-controller /tmp/nibia-agent
    log "Binaries installed."
}

###############################################################################
# 4. Create system user and state directories
###############################################################################
setup_user_and_state() {
    log "Creating system user and state directories..."
    id -u "${SERVICE_USER}" >/dev/null 2>&1 || \
        useradd --system --no-create-home --shell /usr/sbin/nologin "${SERVICE_USER}"

    mkdir -p "${CONTROLLER_STATE_DIR}" "${AGENT_STATE_DIR}"
    chown -R "${SERVICE_USER}:${SERVICE_USER}" "${CONTROLLER_STATE_DIR}" "${AGENT_STATE_DIR}"
    chmod 0700 "${CONTROLLER_STATE_DIR}" "${AGENT_STATE_DIR}"

    log "State directories ready."
}

###############################################################################
# 5. Create systemd service for controller
###############################################################################
create_controller_service() {
    log "Creating systemd service: nibia-controller..."

    cat > /etc/systemd/system/nibia-controller.service <<EOF
[Unit]
Description=NIBIA Fabric Controller
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
ExecStart=${BIN_DIR}/nibia-controller \
    --pair-listen ${LISTEN_ADDR} \
    --secure-listen ${SECURE_ADDR} \
    --relay-listen ${RELAY_ADDR} \
    -state-dir ${CONTROLLER_STATE_DIR}
Restart=always
RestartSec=5
ReadWritePaths=${CONTROLLER_STATE_DIR}
NoNewPrivileges=true
ProtectSystem=full
ProtectHome=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF

    systemctl daemon-reload
    systemctl enable --now nibia-controller

    log "Controller service enabled and started."
}

###############################################################################
# 6. Configure firewall
###############################################################################
configure_firewall() {
    log "Configuring firewall..."
    if command -v ufw >/dev/null 2>&1; then
        ufw allow 8080/tcp   # pairing + web GUI
        ufw allow 8443/tcp   # mTLS node API
        ufw allow 9443/tcp   # RPC relay
        log "ufw rules added (8080, 8443, 9443)."
    else
        log "ufw not found; skipping firewall configuration."
    fi
}

###############################################################################
# 7. Verify
###############################################################################
verify() {
    log "Verifying installation..."
    sleep 3

    if ! systemctl is-active --quiet nibia-controller; then
        err "nibia-controller is not running. Check: journalctl -u nibia-controller -n 50"
    fi

    local ip
    ip="$(hostname -I | awk '{print $1}')"

    log ""
    log "========================================================================"
    log "  NIBIA Fabric Controller installed successfully!"
    log "========================================================================"
    log "  Web GUI:        http://${ip}:8080/gui/"
    log "  Pairing URL:    http://${ip}:8080"
    log "  Secure API:     https://${ip}:8443"
    log "  RPC Relay:      https://${ip}:9443"
    log "  State dir:      ${CONTROLLER_STATE_DIR}"
    log "  Binaries:       ${BIN_DIR}/nibia, nibia-controller, nibia-agent"
    log ""
    log "  Check status:   systemctl status nibia-controller"
    log "  View logs:      journalctl -u nibia-controller -f"
    log "========================================================================"
    log ""
    log "Next: On each worker node, run nibia-agent and pair with:"
    log "  http://${ip}:8080  (use a pairing code from the GUI)"
}

###############################################################################
# Main
###############################################################################
main() {
    require_root
    install_packages
    install_go
    build_binaries
    setup_user_and_state
    create_controller_service
    configure_firewall
    verify
}

main "$@"
