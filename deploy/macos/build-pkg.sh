#!/bin/bash
#
# Build Stem's macOS .pkg installer
#
# Usage:
#   ./build-pkg.sh [BINARY_PATH] [VERSION]
#
# Examples:
#   ./build-pkg.sh ./stem-darwin-arm64 0.3.0
#
# Writes dist/stem-<version>-darwin-arm64.pkg. Apple silicon only.
#
# Requirements:
#   - Xcode command line tools (pkgbuild, productbuild)
#   - the stem binary built for macOS arm64
#

set -e

# cp and pkgbuild otherwise carry extended attributes into the payload as
# AppleDouble ._ files, which the install then drops into /usr/local/stem.
export COPYFILE_DISABLE=1

# Configuration
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
PKG_ID="com.stem"
PKG_NAME="stem"
INSTALL_LOCATION="/usr/local/stem"
BUILD_DIR="$REPO_ROOT/dist/macos-pkg"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

log_info() { echo -e "${GREEN}[INFO]${NC} $1"; }
log_warn() { echo -e "${YELLOW}[WARN]${NC} $1"; }
log_error() { echo -e "${RED}[ERROR]${NC} $1"; }
log_step() { echo -e "${BLUE}[STEP]${NC} $1"; }

# Find binary
BINARY_PATH=""
if [[ -n "$1" && -f "$1" ]]; then
    BINARY_PATH="$1"
elif [[ -f "$REPO_ROOT/stem-darwin-$(uname -m)" ]]; then
    BINARY_PATH="$REPO_ROOT/stem-darwin-$(uname -m)"
elif [[ -f "$REPO_ROOT/bin/stem" ]]; then
    BINARY_PATH="$REPO_ROOT/bin/stem"
else
    log_error "Cannot find stem binary. Please build first with: make build"
    exit 1
fi

# Get version
VERSION="${2:-}"
if [[ -z "$VERSION" ]]; then
    VERSION=$("$BINARY_PATH" version 2>/dev/null | head -1 || echo "0.0.0")
    VERSION="${VERSION#v}"
fi

# Architecture of the binary, not of the build host: the release builds the
# arm64 package from the darwin archive on whatever runner it gets.
ARCH=$(lipo -archs "$BINARY_PATH")
if [[ "$ARCH" != "arm64" ]]; then
    log_error "Stem ships for Apple silicon only; the binary is: $ARCH"
    exit 1
fi

log_info "Building macOS .pkg installer"
echo "  Binary:       $BINARY_PATH"
echo "  Version:      $VERSION"
echo "  Architecture: $ARCH"
echo

# Clean and create build directory
log_step "1/6 Preparing build directory..."
rm -rf "$BUILD_DIR"
mkdir -p "$BUILD_DIR/payload$INSTALL_LOCATION"
mkdir -p "$BUILD_DIR/payload$INSTALL_LOCATION/launchd"
mkdir -p "$BUILD_DIR/scripts"
mkdir -p "$BUILD_DIR/resources"

# Copy binary
log_step "2/6 Copying binary..."
cp "$BINARY_PATH" "$BUILD_DIR/payload$INSTALL_LOCATION/$PKG_NAME"
chmod 755 "$BUILD_DIR/payload$INSTALL_LOCATION/$PKG_NAME"

# A running product cannot remove itself, so the way out ships with it.
install -m 0755 "$REPO_ROOT/deploy/macos/uninstall.sh" "$BUILD_DIR/payload$INSTALL_LOCATION/uninstall.sh"
install -m 0644 "$REPO_ROOT/LICENSE" "$BUILD_DIR/payload$INSTALL_LOCATION/LICENSE"

# Sign the daemon. Notarization rejects a package containing an unsigned
# executable, and the three things it checks are all set here: a Developer ID
# signature, the hardened runtime, and a secure timestamp. Skipped only when no
# identity is present, so a local dev build still works; such a package cannot
# be notarized, which is stated rather than discovered at submission.
SIGN_IDENTITY="${STEM_SIGN_IDENTITY:-Developer ID Application}"
if security find-identity -v -p codesigning | grep -q "$SIGN_IDENTITY"; then
    codesign --force --timestamp --options runtime \
        --sign "$SIGN_IDENTITY" \
        "$BUILD_DIR/payload$INSTALL_LOCATION/$PKG_NAME"
    codesign --verify --strict "$BUILD_DIR/payload$INSTALL_LOCATION/$PKG_NAME"
else
    log_warn "No '$SIGN_IDENTITY' identity: shipping an unsigned daemon; this package cannot be notarized."
fi

# Copy launchd plist
log_step "3/6 Copying launchd configuration..."
cp "$REPO_ROOT/deploy/launchd/com.stem.plist" "$BUILD_DIR/payload$INSTALL_LOCATION/launchd/"
cp "$REPO_ROOT/deploy/launchd/com.stem.update.plist" "$BUILD_DIR/payload$INSTALL_LOCATION/launchd/"
cp "$REPO_ROOT/deploy/launchd/com.stem.update-boot.plist" "$BUILD_DIR/payload$INSTALL_LOCATION/launchd/"

# /Applications/Stem.app, the Launchpad and Finder entry, runs `stem open`. The
# icon is the UI's own; the largest source is 512 px, so the iconset stops at
# 512x512 (256@2x).
log_step "3b/6 Building Stem.app..."
LAUNCHER_APP="$BUILD_DIR/payload/Applications/Stem.app"
mkdir -p "$LAUNCHER_APP/Contents/MacOS" "$LAUNCHER_APP/Contents/Resources"
sed -e "s|<string>0\.0\.0</string>|<string>$VERSION</string>|g" \
    "$SCRIPT_DIR/launcher/Info.plist" > "$LAUNCHER_APP/Contents/Info.plist"
plutil -lint "$LAUNCHER_APP/Contents/Info.plist" > /dev/null
cp "$SCRIPT_DIR/launcher/stem-open" "$LAUNCHER_APP/Contents/MacOS/stem-open"
chmod 755 "$LAUNCHER_APP/Contents/MacOS/stem-open"
ICONSET="$BUILD_DIR/Stem.iconset"
mkdir -p "$ICONSET"
for spec in 16x16:16 16x16@2x:32 32x32:32 32x32@2x:64 128x128:128 128x128@2x:256 \
    256x256:256 256x256@2x:512 512x512:512; do
    px="${spec#*:}"
    sips -z "$px" "$px" "$REPO_ROOT/ui/public/android-chrome-512x512.png" \
        --out "$ICONSET/icon_${spec%:*}.png" > /dev/null
done
iconutil -c icns "$ICONSET" -o "$LAUNCHER_APP/Contents/Resources/Stem.icns"
rm -rf "$ICONSET"
if security find-identity -v -p codesigning | grep -q "$SIGN_IDENTITY"; then
    codesign --force --timestamp --options runtime \
        --identifier net.mustardseed.stem.open \
        --sign "$SIGN_IDENTITY" \
        "$LAUNCHER_APP"
    codesign --verify --strict "$LAUNCHER_APP"
fi

# Copy scripts
log_step "4/6 Preparing installation scripts..."
cp "$SCRIPT_DIR/scripts/preinstall" "$BUILD_DIR/scripts/"
cp "$SCRIPT_DIR/scripts/postinstall" "$BUILD_DIR/scripts/"
cp "$REPO_ROOT/deploy/launchd/launchd-jobs.sh" "$BUILD_DIR/scripts/"
chmod 755 "$BUILD_DIR/scripts/preinstall"
chmod 755 "$BUILD_DIR/scripts/postinstall"

# Copy resources
cp "$SCRIPT_DIR/resources/welcome.html" "$BUILD_DIR/resources/"
cp "$SCRIPT_DIR/resources/conclusion.html" "$BUILD_DIR/resources/"

# Build component package. Stem.app belongs in /Applications, so the installer
# must not update a copy it finds elsewhere.
# Without a version check the app also goes back when Installer puts an older
# Stem on: by itself it keeps the newer app beside the older program.
log_step "5/6 Building component package..."
pkgbuild --analyze --root "$BUILD_DIR/payload" "$BUILD_DIR/component.plist"
plutil -replace 0.BundleIsRelocatable -bool NO "$BUILD_DIR/component.plist"
plutil -replace 0.BundleIsVersionChecked -bool NO "$BUILD_DIR/component.plist"
pkgbuild \
    --root "$BUILD_DIR/payload" \
    --component-plist "$BUILD_DIR/component.plist" \
    --identifier "$PKG_ID.pkg" \
    --version "$VERSION" \
    --scripts "$BUILD_DIR/scripts" \
    --install-location "/" \
    "$BUILD_DIR/stem-component.pkg"

# The "Trust Stem's certificate" choice: no payload, only the script that runs
# `stem install-ca`. Like the choice below it sits after the component in
# distribution.xml, so the binary is in place and the service has been started.
mkdir -p "$BUILD_DIR/trust-scripts"
cp "$SCRIPT_DIR/trust-scripts/postinstall" "$REPO_ROOT/deploy/launchd/launchd-jobs.sh" "$BUILD_DIR/trust-scripts/"
pkgbuild \
    --nopayload \
    --identifier "$PKG_ID.trust.pkg" \
    --version "$VERSION" \
    --scripts "$BUILD_DIR/trust-scripts" \
    "$BUILD_DIR/stem-trust.pkg"

# The "Automatic updates" choice: no payload, only the script that turns the
# automatic mode on. It sits after the component in distribution.xml, so the binary is
# in place when it runs.
pkgbuild \
    --nopayload \
    --identifier "$PKG_ID.autoupdate.pkg" \
    --version "$VERSION" \
    --scripts "$SCRIPT_DIR/autoupdate-scripts" \
    "$BUILD_DIR/stem-autoupdate.pkg"

# The hidden "Open the setup page" choice, always installed and last: no
# payload, only the script that opens the first-run page in the console user's
# browser once the service runs and its certificate is trusted.
mkdir -p "$BUILD_DIR/open-scripts"
cp "$SCRIPT_DIR/open-scripts/postinstall" "$REPO_ROOT/deploy/launchd/launchd-jobs.sh" "$BUILD_DIR/open-scripts/"
pkgbuild \
    --nopayload \
    --identifier "$PKG_ID.open-setup.pkg" \
    --version "$VERSION" \
    --scripts "$BUILD_DIR/open-scripts" \
    "$BUILD_DIR/stem-open-setup.pkg"

# Create distribution.xml with version substituted
sed "s/__VERSION__/$VERSION/g" "$SCRIPT_DIR/distribution.xml" > "$BUILD_DIR/distribution.xml"

# Build final product package
log_step "6/6 Building final package..."
PKG_OUTPUT="$REPO_ROOT/dist/stem-${VERSION}-darwin-${ARCH}.pkg"
mkdir -p "$(dirname "$PKG_OUTPUT")"

# A Developer ID *Installer* certificate is a different certificate from the
# Application one used on the binary. Signing here, rather than with a later
# productsign, keeps the package signed from the moment it exists.
SIGN_PKG=()
if [[ -n "${STEM_INSTALLER_IDENTITY:-}" ]]; then
    SIGN_PKG=(--sign "${STEM_INSTALLER_IDENTITY}" --timestamp)
fi

productbuild \
    --distribution "$BUILD_DIR/distribution.xml" \
    --resources "$BUILD_DIR/resources" \
    --package-path "$BUILD_DIR" \
    "${SIGN_PKG[@]}" \
    "$PKG_OUTPUT"

# Clean up intermediate files
rm -rf "$BUILD_DIR"

if pkgutil --payload-files "$PKG_OUTPUT" | grep '/\._'; then
    log_error "Payload contains AppleDouble ._ files (listed above)"
    exit 1
fi

echo
log_info "Package built successfully: $PKG_OUTPUT"
echo "  Install: double-click the .pkg in Finder, or sudo installer -pkg $PKG_OUTPUT -target /"
echo
