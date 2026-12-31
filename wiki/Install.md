brr is a direct download: no store, no account, no installer to click through.

## Download

Get the file for your system from the [latest release](https://github.com/utluiz/brr/releases/latest).

| System | File | Then |
|---|---|---|
| macOS 13 or later | `brr-<version>-macos.dmg` | Open it and drag **brr** into Applications |
| Windows, Intel or AMD | `brr-<version>-windows-x64.zip` | Unzip it anywhere and run `brr.exe` |
| Windows on Arm | `brr-<version>-windows-arm64.zip` | Unzip it anywhere and run `brr.exe` |
| Ubuntu 24.04, Debian 12, or later | `brr_<version>_amd64.deb` or `_arm64.deb` | `sudo apt install ./brr_<version>_amd64.deb` |
| Other Linux | `brr-<version>-linux-x64.tar.gz` or `-arm64.tar.gz` | Unpack it; `README.txt` inside names the packages to install |

Only want the terminal? The `brr-cli-…` files hold the [command-line program](Command-Line) alone.

## First launch

The downloads are not signed with a certificate, so the system asks once whether you trust the app.

- **macOS:** open **System Settings → Privacy & Security**, scroll to the message about brr and choose **Open Anyway**.
- **Windows:** in "Windows protected your PC", choose **More info**, then **Run anyway**.

To check a download first, compare it with `SHA256SUMS` from the same release:

```sh
shasum -a 256 -c SHA256SUMS
```

## Optional extras

Nothing below happens unless you choose it, and each one can be taken back.

| Extra | Where | What it does |
|---|---|---|
| `brr` in the terminal | **Command Line Tool…** in the **brr** menu (macOS) or **Help** (Windows, Linux) | Puts the command-line program on the path. The dialog shows the command that does the same by hand. The `.deb` has already done it |
| **Rename with brr** in the file manager | Finder and Files (Nautilus) show it once the app is installed. On Windows, turn on **File → Show in Explorer's Right-Click Menu** | Opens brr on the folder you right-clicked |

## Update

Choose **Check for Updates…** next to **About**. brr tells you whether a later version exists and opens its download page. It installs nothing by itself.

## Remove

Delete the app (or `sudo apt remove brr`). Your settings and saved recipes stay in the [settings folder](Files-and-Settings) until you delete that too.
