<p align="center"><img src="desktop/frontend/public/tuneport.png" width="72" alt=""></p>
<h1 align="center">TunePort</h1>
<p align="center"><strong>Move playlists and liked tracks from Yandex Music to Spotify</strong></p>
<p align="center">Windows 10/11 x64 · 0.9.1 · Public beta · <a href="README.md">Русский</a></p>

<p align="center">
  <a href="https://github.com/Krusha24/TunePort/releases/download/v0.9.1/TunePort-0.9.1-windows-x64-setup.exe"><strong>Download installer</strong></a>
  &nbsp; · &nbsp; <a href="https://github.com/Krusha24/TunePort/releases/download/v0.9.1/TunePort-0.9.1-windows-x64-portable.zip">Portable ZIP</a>
  &nbsp; · &nbsp; <a href="https://github.com/Krusha24/TunePort/releases/tag/v0.9.1">All files and SHA-256</a>
</p>

TunePort finds tracks on Spotify and lets you check the recording before adding it. Keep the studio version, choose a remix or skip a track. You can start for free without Spotify Premium or developer credentials.

![Selecting tracks from a Yandex Music collection](docs/images/tracks-en.png)

## Your first transfer

1. **Load your music.** Paste a public Yandex Music playlist link, or open **Liked tracks** and select your Yandex ID archive.
2. **Pick a few tracks.** Choose **No sign-in → Find links**.
3. **Review the matches.** Click **Review one by one**. Open links in Spotify and confirm the recordings you want. Try **Check Kworb** for missing tracks or paste a Spotify track link yourself.
4. **Paste into Spotify.** Click **Copy links**. Open an empty playlist in Spotify for Windows, click outside the search box and press **Ctrl+V**.

TunePort copies confirmed links in their original order, including tracks hidden by filters. By default, it keeps the first occurrence of each link. Enable **Keep duplicates** to include repeats.

<details>
<summary><strong>More screenshots: import and version comparison</strong></summary>

Start with a playlist, a Yandex ID archive or a TunePort JSON export.

![Import options](docs/images/start-en.png)

Connect Spotify to compare artist, album and duration side by side. The screenshots use fictional tracks.

![Comparing a Yandex Music track with the first of two Spotify versions](docs/images/review-en.png)

</details>

## Which search should I use?

| Goal | How it works |
|---|---|
| Try it without setup | ListenBrainz and Kworb can find some of your tracks. Check the links and confirm them individually or in bulk. |
| Find more recordings | Connect your Spotify account using a personal Client ID. Spotify requires Premium for the app owner in Personal mode. You can resume an interrupted search from History. |
| Add to Liked Songs | After a Spotify catalog search, confirm the direct transfer. History can undo changes made through TunePort, not tracks pasted into Spotify. |

## Setup and troubleshooting

**Install.** Run the installer or extract the ZIP and open `TunePort.exe`. Both editions share the same Windows profile. TunePort uses [Microsoft Edge WebView2](https://developer.microsoft.com/microsoft-edge/webview2/). Choose **Settings → Language → English** to switch languages.

**Verify a download.** The binaries are unsigned. Windows may display a SmartScreen warning. In PowerShell, run `Get-FileHash .\TunePort-0.9.1-windows-x64-setup.exe -Algorithm SHA256` and compare the result with the matching line in `SHA256SUMS.txt` on the release page. For the ZIP, substitute its filename.

**Import liked tracks.** Request a Music data export from Yandex ID. Supply the `.zip` or `.7z` archive and its password in TunePort. Only `music/likes.json` is read. TunePort looks up track IDs online. It shows the newest likes first and keeps the most recent occurrence of each ID by default. An import replaces the current local collection.

**Connect Spotify (optional).** Click **Connect Spotify**. Create an app in the [Spotify Developer Dashboard](https://developer.spotify.com/dashboard) with `http://127.0.0.1:8888/callback` as the redirect URI. Enter its Client ID, never its secret, in the same TunePort dialog. Sign in through your browser and check the result in TunePort.

**HTTP 403.** Check service availability in your region, the Spotify account in your default browser, the Client ID and the app's user permissions. A browser-only VPN does not usually cover TunePort's own requests.

**Interrupted operations.** Resume a search from History using the same account. Spotify rate limits can persist across restarts. If a direct transfer or rollback loses its connection, use **Check against Spotify** in History before taking further action. TunePort does not automatically remove uncertain likes.

**Updates.** Use **Settings → About → Check for updates**. Checks are manual and exclude GitHub prereleases. Close TunePort before installing an update or extracting a new ZIP.

## Privacy

No TunePort account or telemetry. TunePort stores settings, your collection, history and cache under `%APPDATA%\TunePort\desktop`. Uninstalling keeps this folder. Windows DPAPI protects saved Spotify refresh tokens. Clear **Remember me on this computer** for a temporary session. Collections, history and exports are not encrypted by TunePort.

The archive and its password stay on your computer. Yandex receives playlist, track ID and artwork requests, including cover lookups for local lists. ListenBrainz receives track titles, artists and albums. Kworb sees requests for charts and specific artist pages. Connected searches send track information to Spotify; optional matching queries may also reach Deezer and iTunes. Update checks contact GitHub. [Full privacy notice in Russian](PRIVACY.md).

## Build and feedback

Use Go 1.26+, Node.js 22.16+, npm and Inno Setup 6 on Windows x64. From a clean Git checkout:

```powershell
.\scripts\package-windows.ps1 -ISCC 'C:\Program Files (x86)\Inno Setup 6\ISCC.exe' -IncludeSource
```

The script builds the current commit in an isolated checkout and verifies the files under `dist\<version>`. Adjust the compiler path as needed.

[Report a bug or suggest a feature](https://github.com/Krusha24/TunePort/issues/new/choose). Please omit private playlists, credentials, archives and profile files.

© 2026 [Krusha24](https://github.com/Krusha24) · [GPL-3.0-only](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.txt) · [Service logos](desktop/ASSETS.md)
