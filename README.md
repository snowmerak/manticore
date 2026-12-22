# Manticore

Manticore is a Windows and Linux desktop app for using multiple Tailscale networks at once. Keep a work tailnet in the official client and add a personal one in Manticore, or manage both in Manticore. Each added profile runs an independent [tsnet](https://tailscale.com/docs/features/tsnet) node with its own identity and loopback SOCKS5 port.

With routing enabled, a device such as `macstudio` is available to ordinary applications at `http://macstudio:1234`, `http://macstudio:13131`, or any other TCP port it serves. You can still use `localhost:1234` for a service on your own machine.

[Download installers](https://github.com/snowmerak/manticore/releases) · [Build from source](#build-from-source) · [Publish a release](#publish-a-release)

## Install

Choose `amd64` for Intel and AMD x64 machines or `arm64` for 64-bit ARM machines. The official Tailscale client is optional for both installers.

| Platform | Release asset | Requirements |
| --- | --- | --- |
| Windows | `Manticore-VERSION-windows-ARCH-setup.exe` | WebView2 Runtime and permission to install under Program Files |
| Debian / Ubuntu | `manticore_VERSION_linux_ARCH.deb` | GTK 4, WebKitGTK 6.0 and a Secret Service keyring, available on Debian 13 and Ubuntu 24.04 |

**Windows** — Run the installer for your architecture, then launch Manticore from the Start menu. The installer includes the matching [Wintun](https://www.wintun.net/) 0.14.1 DLL and its license. The build verifies the official archive and the routing helper verifies the bundled DLL. The app and installer are unsigned.

Starting with 0.4.1, Windows Setup asks the running app to quit, including when it is in the tray. Active connections close while Manticore removes its temporary routes. If the app or its files are still busy, Setup offers Retry or Cancel before replacing anything. Launch Manticore again after the upgrade to reconnect your saved profiles.

**Linux** — Quit Manticore from the tray before upgrading. In a directory containing the downloaded package, run the following commands. APT installs the declared dependencies. Use a graphical session with a tray and a polkit authentication agent for routing.

```sh
sudo apt install ./manticore_*_linux_$(dpkg --print-architecture).deb
manticore
```

For SSH, install an OpenSSH client and, on Linux, a terminal providing `x-terminal-emulator`. For the Web shortcut on added tailnets, install Chrome or Edge on Windows, or Chrome, Chromium or Edge on Linux.

## Connect a tailnet

The interface is currently in Korean. These steps include the labels shown in the app.

1. Choose **Tailnet 추가** (Add tailnet). Enter a unique label and an unused local port. The first default is `1055`.
2. Choose **추가** (Add), then **로그인** (Sign in). Select the intended account and tailnet in your browser. Your administrator may need to approve the new node.
3. Repeat for other tailnets. Use **모든 기기** (All devices) to search by name, IP or profile. Check the tailnet label if names or addresses overlap.
4. Use **SSH**, **Web** or **API** in the device row. These shortcuts work without system-wide routing.

If the official client is available, Manticore reads its status and displays its devices. Manage that connection in the official client. Signing in to an added profile creates a separate node.

| Shortcut | Official client | Added profile |
| --- | --- | --- |
| SSH | OpenSSH to the peer | OpenSSH through a temporary loopback relay, with host keys scoped by profile, IP and port |
| Web | Default browser | A separate browser profile using that tailnet's SOCKS5 proxy |
| API | Copy a direct curl command | Copy a curl command with proxy-side name resolution |

For example, use the first profile directly from a terminal with `curl --proxy socks5h://127.0.0.1:1055 http://macstudio:1234/v1/models`. Use `curl.exe` in Windows PowerShell. The proxy accepts known peers only. External sites and redirects may fail in the dedicated browser profile.

## Start automatically at login

Open **설정** (Settings), enable **로그인 시 자동 실행** (Start at login) and choose **저장** (Save). This is off by default and applies to the current user. At the next desktop sign-in, Manticore starts in the tray and reconnects unpaused profiles. Launching the app manually opens its window. Routing may still require a Windows or polkit approval prompt.

The switch controls the Windows user startup entry or Linux XDG desktop autostart entry. It does not install a boot service. Turn it off and save to remove the entry. This leaves the current session running. If you move a standalone executable, disable startup first and enable it again from its new location.

## Route TCP by device name

Routing is off by default. You can choose individual devices or turn on automatic routing for all added profiles.

- **Individual devices** — Click the route icon beside SSH and choose **라우팅 켜기** (Enable routing).
- **Automatic routing** — Open **설정** (Settings), enable **상시 라우팅 항상 켜기** (Always route), and choose **저장** (Save). Manticore checks connected profiles every five seconds, including while hidden in the tray. It adds new peers and removes routes for peers that disappear. A listed offline device can have a route, but its services are reachable only when it is online.
- **Turn automatic routing off** — Disable the switch and save. Manticore restores your previous individual selections. Choose **해제** (Remove) to clear a manual route.
- **This computer** — Manticore compares Tailscale node IDs across the official client and local profiles. Recognized local nodes stay visible as **이 PC** (This PC) and are excluded from automatic routing and its device count. A shared name or IP alone does not identify this computer.
- **Name conflicts** — Automatic routing keeps available short names. If a name is already used by another tailnet, LAN DNS or the hosts file, Manticore tries an alias using the profile port, such as `laptop-1055`, then `laptop-1055-2`. The original name still reaches its existing destination. Search for the alias or click the blue route icon to copy it. Manual routes keep the exact name you selected. Unresolved DNS errors, exhausted aliases and conflicting IP routes can still prevent activation.

Approve the routing helper when prompted. One helper serves all devices in a session. If you cancel, choose **다시 시도** (Retry) to request approval again. A new session may require another approval.

```sh
curl http://macstudio:1234/v1/models
curl http://macstudio:13131/
```

The service must listen on an address reachable through Tailscale. Check tailnet access rules, the remote firewall and any proxy exclusions on your client. For HTTPS, use a hostname covered by the server certificate. Routing supports TCP to peers only. UDP, ICMP, exit nodes and subnet routing are outside its scope.

## Permissions and local data

- The desktop app runs as your user. The elevated helper creates a Wintun adapter on Windows or a TUN interface via `/dev/net/tun` on Linux. Linux uses `pkexec` and `iproute2`. Each device gets a temporary IPv4 host route in `198.19.0.0/16` and a hosts entry marked `# Manticore TCP`. Manticore leaves the default route and DNS server settings alone.
- Hosts entries affect all users on the machine. The SOCKS5 listeners bind to `127.0.0.1` without authentication. Other local users and processes can use them. Enable automatic routing only for trusted tailnets on a trusted computer.
- Closing the window hides it in the tray. Choose **종료** (Quit) to stop the app and clean up routes. If a forced shutdown leaves stale names, check the marked lines in the system hosts file.
- Settings, profiles, node keys and browser profiles live under `%LOCALAPPDATA%\Manticore` on Windows and `$XDG_CONFIG_HOME/Manticore` (normally `~/.config/Manticore`) on Linux. Keep this directory private. Unpaused profiles reconnect on launch. Removing a profile deletes its local node state. Browser data and the node record in the Tailscale admin console require separate cleanup.

### Protecting node credentials

On first launch after upgrading from 0.4.2 or earlier, Manticore encrypts each added profile's `nodes/<profile>/tailscaled.state`, including paused profiles. It verifies the encrypted data before replacing the original file. Older builds cannot read the new format. Backups made before the upgrade may still contain unencrypted private keys.

- **Windows** uses current-user DPAPI. The profile directory and state file grant access to your Windows account and SYSTEM.
- **Linux** uses AES-256-GCM with a separate random key for each profile in the desktop Secret Service. The DEB installs `libsecret-tools` and recommends GNOME Keyring. For automatic startup, configure your desktop to unlock the keyring at sign-in. Removing a profile also requests deletion of its keyring entries.

If protection fails, Manticore stops that profile and leaves existing state in place, which can still be plaintext if migration failed. Check file permissions and unlock the original account or keyring. Choose **다시 연결** (Reconnect) to retry. Losing the key may require removing the profile and signing in again.

This protection covers the added nodes' state at rest. Profile labels, ports, route names, settings and browser data are separate. Programs running as your signed-in user may still access credentials. The official Tailscale client manages its own credentials.

## Build from source

Use the Go toolchain specified in [go.mod](go.mod), Node.js 24 and npm. The frontend uses Svelte and Vite. Build the frontend before running Go tests because the app embeds `frontend/dist`.

### Windows

Use PowerShell 7. Install NSIS 3 with `makensis.exe` available on PATH or in its default Program Files location for installer builds. The script installs frontend dependencies, checks Svelte, builds assets, runs native Go tests and generates Windows resources.

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
.\build.ps1
.\build.ps1 -Installer -Architecture amd64 -Version v1.2.3
.\build.ps1 -Installer -Architecture arm64 -Version v1.2.3
```

Use `-SkipInstall` to reuse an existing frontend dependency installation. The default build writes `bin/Manticore.exe`. For routing, this development build needs a matching Wintun DLL beside the executable or the copy installed by Windows Tailscale. Installer builds fetch the official archive and package the DLL automatically.

### Linux

Use a Debian or Ubuntu build host with Bash, binutils, dpkg, GTK 4 and WebKitGTK 6.0. The Wails `purego` backend loads the desktop libraries at runtime.

```sh
npm --prefix frontend ci
npm --prefix frontend run check
npm --prefix frontend run build
export CGO_ENABLED=0
go test -tags purego ./...
mkdir -p bin
version=1.2.3
go build -trimpath -tags production,purego -ldflags "-s -w -X main.version=v$version" -o bin/manticore .
bash build/package-linux.sh "$version" "$(go env GOARCH)" bin/manticore
```

## Publish a release

The [release workflow](.github/workflows/release.yml) builds four installers and attaches them with `SHA256SUMS` to the same GitHub Release.

1. Push the workflow and source to GitHub. Make sure Actions is enabled and the publishing job can use `contents: write`.
2. To test packaging, choose **Actions → Release installers → Run workflow**. Choose a ref and a version such as `v1.2.3-rc.1`. Download the four workflow artifacts from the run. Manual runs do not publish a release.
3. Create a GitHub Release pointing to the intended commit and publish it. Use a tag such as `v1.2.3`, `1.2.3` or `v1.2.3-rc.1`. Publishing a prerelease also triggers the workflow. Saving a draft or pushing a tag alone does not.
4. Wait for all four builds and the upload job. Compare a download with `SHA256SUMS` using `Get-FileHash` or `sha256sum`. Debian package versions use `~` for prereleases so that APT sorts them before the final version.

The upload job uses the repository's GitHub token. Existing assets with matching names are never overwritten. Resolve name conflicts before retrying a partial upload. This workflow requires releases that accept new assets after publication. For immutable releases, run the manual build first and attach the artifacts to the draft before publishing.
