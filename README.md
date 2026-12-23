# SubPas

SubPas corrects the timing of a downloaded subtitle, so that it fits your movie. It does not change the movie: there is no re-encoding, so 4K, HDR and the original sound stay the same.

*Petunjuk dalam bahasa Indonesia ada [di bawah](#bahasa-indonesia).*

![The SubPas window after a match](docs/window.png)

## Install

Get the newest files from the [Releases page](https://github.com/evan-emelga/subpas/releases/latest).

| Computer | File |
|---|---|
| Windows 10 or 11 (64-bit) | `SubPas-...-windows-setup.exe`, or the `portable.zip` if you do not want to install |
| Mac with Apple silicon (M1 or newer) | `SubPas-...-macos.dmg` |

The app has no paid certificate, so the first start shows a warning:

- **Windows:** click **More info**, then **Run anyway**.
- **Mac:** open the app once and close the warning. Then open **System Settings > Privacy & Security** and click **Open Anyway**.

## Use

1. Drop the movie and the subtitle in the window.
2. Click **Match the subtitle**.
3. Copy the movie and the new subtitle to your drive.

The new subtitle is next to the movie and has the same name, for example `Movie.mkv` and `Movie.srt`. Kodi, OSMC, MPC and VLC load it automatically. If you prefer one file, click **Make the MKV**.

| | Supported files |
|---|---|
| Movie | MKV, MP4, MOV, AVI, TS, WebM |
| Subtitle | SRT, ASS, SSA, VTT, and the text types of SUB and TXT (MicroDVD, MPL2, SubViewer, TMPlayer) |

An ASS file keeps its styles. The other types become SRT. Picture subtitles (`.sub` with `.idx`) are not supported as input.

## How it finds the timing

1. If the movie has its own subtitle track in any language, SubPas compares with that track.
2. If not, it listens to the full audio track and finds the parts where people speak.
3. It finds the offset, a different speed (25 fps and 23.976 fps), and places where a scene was cut or added.
4. It measures the remaining error at 8 points from the start to the end, and shows them.

If the result is not certain, for example for a different movie, SubPas says so and saves nothing until you decide.

Everything runs on your computer. SubPas sends nothing to the internet.

### Test results

These subtitles were made by volunteers for other copies of the same film. The error is the difference from an answer key, a second subtitle that is in sync.

| Film and subtitle | Problem | Typical error after the match | Lines with an error above 0.6 s |
|---|---|---|---|
| His Girl Friday, French | 11 seconds late | 0.04 s | 0% |
| His Girl Friday, Spanish | 7 parts, up to 10 seconds early | 0.07 s | 4.2% |
| Charade, Spanish | 4 parts, up to 1.1 seconds | 0.24 s | 0.1% |
| Night of the Living Dead, Spanish | 5 parts, up to 33 seconds early | 0.16 s | 3.0% |

All lines with a larger error are within 40 lines of a cut, because the exact line of a cut is not always clear.

## Command line

```
SubPas match [-mkv] MOVIE SUBTITLE
```

The exit code is 0 for a sure match, 2 for a doubtful match that was not saved, and 1 for an error.

## Development

You need Go 1.26, and `ffmpeg` and `ffprobe` in your `PATH`.

```
go test ./internal/...
go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.4 build -skipbindings
```

| Folder | Content |
|---|---|
| `internal/subtitle` | reads and writes subtitle formats |
| `internal/speech` | finds speech (the Silero VAD network in plain Go) |
| `internal/align` | finds the offset, the speed and the cuts |
| `internal/media` | reads and copies video files with FFmpeg |
| `internal/job` | connects the steps |
| `frontend` | the window, without a build step |

To publish a version, push a tag such as `v1.0.0`. GitHub Actions builds, tests and publishes the files.

## Bahasa Indonesia

SubPas menyesuaikan waktu subtitle dengan film. File film tidak diubah, jadi kualitas 4K, HDR, dan suaranya tetap sama.

**Pasang:** ambil `SubPas-...-windows-setup.exe` dari [halaman Releases](https://github.com/evan-emelga/subpas/releases/latest), lalu buka. Kalau Windows menampilkan peringatan, klik **More info** (Info selengkapnya), lalu **Run anyway** (Tetap jalankan).

**Pakai:**

1. Taruh film dan subtitle di jendela SubPas.
2. Klik **Cocokkan subtitle**.
3. Salin film dan subtitle baru ke harddisk. Nama keduanya sama, jadi Kodi dan OSMC langsung memuat subtitle.

Kalau masih kurang pas, klik **Lebih cepat** atau **Lebih lambat**. Kalau ingin satu file saja, klik **Buat MKV**.

## Licenses

See [THIRD_PARTY.md](THIRD_PARTY.md) for FFmpeg, Silero VAD and the other parts.
